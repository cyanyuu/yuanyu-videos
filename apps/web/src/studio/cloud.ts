import { useEffect, useSyncExternalStore } from "react";
import { storage } from "@infinite-canvas/workbench/services/storage/runtime";
import { useCanvasStore, type CanvasProject } from "@infinite-canvas/workbench/stores/canvas/use-canvas-store";
import { useAgentChatStore } from "@infinite-canvas/workbench/stores/use-agent-chat-store";
import { exportProjectArchive, importProjectArchive } from "@infinite-canvas/workbench/lib/canvas/work-archive";

export type StudioUser = { id: number; email: string; username: string; displayName: string; provider: "local" | "yuanyu"; yuanyuLinked: boolean; yuanyuUsername?: string; admin: boolean };
export type CloudProject = { id: string; name: string; revision: number; size: number; updatedAt: string };
export type StudioLimits = { projects: number; userBytes: number; imageBytes: number; videoBytes: number };
type CloudLink = { remoteId: string; revision: number; enabled: boolean };
type StudioState = {
    loading: boolean; user: StudioUser | null; limits: StudioLimits | null;
    usedBytes: number; projects: CloudProject[]; links: Record<string, CloudLink>;
    syncing: string[]; errors: Record<string, string>; error: string;
};
let state: StudioState = { loading: true, user: null, limits: null, usedBytes: 0, projects: [], links: {}, syncing: [], errors: {}, error: "" };
const listeners = new Set<() => void>();
const pending = new Set<string>();
const jobs = new Map<string, Promise<void>>();
const queued = new Map<string, number>();
const lifecycle = new Map<string, number>();
const timers = new Map<string, ReturnType<typeof setTimeout>>();
// Export reads these immutable store records; avoid expanding the recursive readonly mapped type at this boundary.
const exportCloudArchive = exportProjectArchive as unknown as (projects: readonly CanvasProject[], signal: AbortSignal) => Promise<Blob>;
let running = false;
let identity = 0;
let controller = new AbortController();
let loadingAccount: Promise<void> | undefined;

function publish(patch: Partial<StudioState>) {
    state = { ...state, ...patch };
    listeners.forEach((listener) => listener());
}

export function useStudioAccount() {
    return useSyncExternalStore((listener) => { listeners.add(listener); return () => listeners.delete(listener); }, () => state);
}

export class StudioApiError extends Error {
    constructor(public status: number, message: string) { super(message); }
}

export async function studioRequest(path: string, options: RequestInit = {}) {
    const headers = new Headers(options.headers);
    headers.set("X-Requested-With", "YuanyuStudio");
    if (path.startsWith("cloud/") && state.user) headers.set("X-Studio-User", String(state.user.id));
    if (options.body && !(options.body instanceof FormData) && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
    const response = await fetch(`/api/${path}`, { ...options, headers, credentials: "same-origin", cache: "no-store" });
    if (!response.ok) {
        if (response.status === 401) location.replace("/account");
        const payload = await response.json().catch(() => ({})) as { error?: string; message?: string };
        throw new StudioApiError(response.status, payload.message || payload.error || "Request failed");
    }
    return response;
}

function resetIdentity(user: StudioUser | null) {
    identity++;
    controller.abort();
    controller = new AbortController();
    pending.clear();
    queued.clear();
    for (const timer of timers.values()) clearTimeout(timer);
    timers.clear();
    publish({ user, projects: [], links: {}, syncing: [], errors: {}, usedBytes: 0 });
}

export async function reloadAccount() {
    if (loadingAccount) return loadingAccount;
    loadingAccount = (async () => {
        let requestedIdentity = identity;
        try {
            const response = await studioRequest("auth/me");
            const data = await response.json() as { user: StudioUser; limits: StudioLimits; usedBytes: number };
            const { browserUserScope } = await import("@infinite-canvas/workbench/utils/indexed-db");
            if (browserUserScope !== `yuanyu:${data.user.id}`) {
                resetIdentity(null);
                location.replace("/account");
                return;
            }
            if (requestedIdentity !== identity) return;
            if (state.user?.id !== data.user.id) resetIdentity(data.user);
            requestedIdentity = identity;
            publish({ user: data.user, limits: data.limits, usedBytes: data.usedBytes, error: "" });
            const current = identity;
            const links = await storage.preferences.getItem<Record<string, CloudLink>>(`studio-cloud:${data.user.id}`) ?? {};
            if (current !== identity) return;
            publish({ links });
            await refreshCloudProjects();
            if (current === identity) for (const [id, link] of Object.entries(links)) if (link.enabled) queueProject(id);
        } catch (error) {
            if (requestedIdentity !== identity) return;
            if (error instanceof StudioApiError && error.status === 401) { resetIdentity(null); publish({ error: "" }); }
            else publish({ error: error instanceof Error ? error.message : "Request failed" });
        } finally { publish({ loading: false }); }
    })().finally(() => { loadingAccount = undefined; });
    return loadingAccount;
}

export async function refreshCloudProjects() {
    if (!state.user) return;
    const current = identity;
    const response = await studioRequest("cloud/projects", { signal: controller.signal });
    const data = await response.json() as { projects: CloudProject[]; usedBytes?: number };
    if (current !== identity) return;
    publish({ projects: data.projects, usedBytes: data.usedBytes ?? data.projects.reduce((sum, project) => sum + project.size, 0) });
}

async function saveLinks(links: Record<string, CloudLink>, current: number) {
    const userId = state.user?.id;
    if (!userId || current !== identity) return;
    publish({ links });
    try { await storage.preferences.setItem(`studio-cloud:${userId}`, links); }
    catch (error) {
        if (current === identity) publish({ links: Object.fromEntries(Object.entries(state.links).map(([id, link]) => [id, { ...link, enabled: false }])) });
        throw error;
    }
}

async function uploadProject(localId: string, current: number, syncVersion: number) {
    const project = useCanvasStore.getState().projects.find((item) => item.id === localId);
    const link = state.links[localId];
    if (!project || !link?.enabled || !state.user || current !== identity) return;
    const signal = controller.signal;
    publish({ syncing: [...state.syncing, localId], errors: { ...state.errors, [localId]: "" } });
    try {
        await useCanvasStore.getState().flush(localId);
        const latest = useCanvasStore.getState().projects.find((item) => item.id === localId);
        if (!latest || current !== identity || !state.links[localId]?.enabled) return;
        await useAgentChatStore.getState().flush(localId);
        const archive = await exportCloudArchive([latest], signal);
        if (current !== identity || !state.links[localId]?.enabled || (lifecycle.get(localId) ?? 0) !== syncVersion) return;
        const form = new FormData();
        form.set("name", latest.title);
        form.set("revision", String(link.revision));
        form.set("archive", archive, "project.zip");
        const response = await studioRequest(`cloud/projects/${encodeURIComponent(link.remoteId)}`, { method: "PUT", body: form, signal });
        const saved = await response.json() as CloudProject;
        if (current !== identity) return;
        await saveLinks({ ...state.links, [localId]: { ...state.links[localId], remoteId: saved.id, revision: saved.revision } }, current);
        await refreshCloudProjects();
    } catch (error) {
        if (current !== identity || signal.aborted) return;
        pending.delete(localId);
        publish({ errors: { ...state.errors, [localId]: error instanceof Error ? error.message : "Cloud sync failed" } });
        await saveLinks({ ...state.links, [localId]: { ...state.links[localId], enabled: false } }, current);
    } finally {
        if (current === identity) publish({ syncing: state.syncing.filter((id) => id !== localId) });
    }
}

async function drainUploads() {
    if (running) return;
    running = true;
    try {
        while (pending.size && state.user) {
            const id = pending.values().next().value!;
            pending.delete(id);
            const version = queued.get(id) ?? 0;
            queued.delete(id);
            const job = uploadProject(id, identity, version);
            jobs.set(id, job);
            await job;
            if (jobs.get(id) === job) jobs.delete(id);
        }
    } catch (error) {
        publish({ error: error instanceof Error ? error.message : "Cloud sync failed" });
    } finally { running = false; }
}

function queueProject(localId: string) {
    if (!state.user || !state.links[localId]?.enabled) return;
    clearTimeout(timers.get(localId));
    timers.set(localId, setTimeout(() => {
        timers.delete(localId);
        if (!state.user || !state.links[localId]?.enabled) return;
        pending.add(localId);
        queued.set(localId, lifecycle.get(localId) ?? 0);
        void drainUploads();
    }, 1000));
}

export async function setProjectSync(localId: string, enabled: boolean) {
    if (!state.user) throw new Error("Sign in to save projects to the cloud");
    const existing = state.links[localId];
    const current = identity;
    lifecycle.set(localId, (lifecycle.get(localId) ?? 0) + 1);
    pending.delete(localId);
    clearTimeout(timers.get(localId));
    timers.delete(localId);
    const remoteId = existing?.remoteId ?? crypto.randomUUID();
    const links = Object.fromEntries(Object.entries(state.links).map(([id, link]) => [id, enabled && link.remoteId === remoteId ? { ...link, enabled: false } : link]));
    await saveLinks({ ...links, [localId]: { remoteId, revision: existing?.revision ?? 0, enabled } }, current);
    if (enabled && current === identity) queueProject(localId);
}

export async function openCloudProject(project: CloudProject, forceNew = false) {
    const existing = Object.entries(state.links).find(([localId, link]) => link.remoteId === project.id && link.revision === project.revision && useCanvasStore.getState().projects.some((local) => local.id === localId));
    if (existing && !forceNew) return existing[0];
    const current = identity;
    const signal = controller.signal;
    const response = await studioRequest(`cloud/projects/${encodeURIComponent(project.id)}`, { signal });
    const revision = Number(response.headers.get("ETag")?.replaceAll('"', "")) || project.revision;
    const archive = await response.blob();
    signal.throwIfAborted();
    if (current !== identity) throw new Error("Session changed");
    const ids = await importProjectArchive(archive, signal);
    if (current !== identity || ids.length !== 1) throw new Error("Invalid project archive");
    const links = Object.fromEntries(Object.entries(state.links).map(([id, link]) => [id, link.remoteId === project.id ? { ...link, enabled: false } : link]));
    await saveLinks({ ...links, [ids[0]]: { remoteId: project.id, revision, enabled: false } }, current);
    return ids[0];
}

export async function deleteCloudProject(project: CloudProject) {
    const current = identity;
    const links = Object.fromEntries(Object.entries(state.links).map(([id, link]) => [id, link.remoteId === project.id ? { ...link, enabled: false } : link]));
    const active: Promise<void>[] = [];
    for (const [id, link] of Object.entries(links)) if (link.remoteId === project.id) {
        pending.delete(id);
        clearTimeout(timers.get(id));
        timers.delete(id);
        lifecycle.set(id, (lifecycle.get(id) ?? 0) + 1);
        const job = jobs.get(id);
        if (job) active.push(job);
    }
    await saveLinks(links, current);
    await Promise.allSettled(active);
    if (current !== identity) return;
    const latest = state.projects.find((item) => item.id === project.id) ?? project;
    await studioRequest(`cloud/projects/${encodeURIComponent(project.id)}`, { method: "DELETE", headers: { "If-Match": String(latest.revision) }, signal: controller.signal });
    if (current !== identity) return;
    await saveLinks(Object.fromEntries(Object.entries(state.links).filter(([, link]) => link.remoteId !== project.id)), current);
    await refreshCloudProjects();
}

export async function logoutStudio() {
    await studioRequest("auth/logout", { method: "POST", body: "{}" });
    resetIdentity(null);
    const { browserUserScope } = await import("@infinite-canvas/workbench/utils/indexed-db");
    sessionStorage.removeItem(`yuanyu:channels:${browserUserScope}`);
    location.replace("/account");
}

export function CloudSyncRuntime() {
    useEffect(() => {
        void reloadAccount();
        const unsubscribe = useCanvasStore.getState().subscribeSaves((receipt) => {
            if (receipt.status === "saved" && receipt.snapshot) queueProject(receipt.projectId);
        });
        const stopChats = storage.chats.subscribe?.(() => {
            for (const [id, link] of Object.entries(state.links)) if (link.enabled) queueProject(id);
        });
        const unsubscribeChats = useAgentChatStore.subscribe((next, previous) => {
            if (previous.run && !next.run) queueProject(previous.run.projectId);
            if (next.run || next.threads === previous.threads) return;
            const changed = new Set([...next.threads, ...previous.threads].filter((thread) => next.threads.find((item) => item.id === thread.id) !== previous.threads.find((item) => item.id === thread.id)).map((thread) => thread.projectId));
            for (const id of changed) queueProject(id);
        });
        return () => { unsubscribe(); stopChats?.(); unsubscribeChats(); };
    }, []);
    return null;
}
