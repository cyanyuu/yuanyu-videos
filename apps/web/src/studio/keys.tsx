import { useState, type FormEvent } from "react";
import { Button } from "@infinite-canvas/plugin-sdk/ui/button";
import { Input } from "@infinite-canvas/plugin-sdk/ui/input";
import { Label } from "@infinite-canvas/plugin-sdk/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@infinite-canvas/plugin-sdk/ui/select";
import { channels } from "@infinite-canvas/workbench/services/channels/runtime";
import { updateChannels, useConfigStore } from "@infinite-canvas/workbench/stores/use-config-store";
import type { ChannelModel, ModelGroup } from "@infinite-canvas/shared/channels";
import { modelCapabilities, type ModelCapability } from "@infinite-canvas/shared/models";
import { ModelExecutionError } from "@infinite-canvas/shared/model-http";
import { useTranslation } from "./i18n";

export const source = "https://yuanyuapi.cyanyuu.com";

const capabilityLabels = { text: "Text", image: "Image", video: "Video", audio: "Audio" } as const;
const defaultScripts: Record<ModelCapability, string> = {
    text: "openai-chat-text",
    image: "openai-image",
    video: "openai-video",
    audio: "openai-audio",
};
const endpointModels: [string, ModelCapability, string][] = [
    ["openai-video", "video", defaultScripts.video],
    ["image-generation", "image", defaultScripts.image],
    ["openai", "text", defaultScripts.text],
    ["openai-response", "text", "openai-text"],
    ["anthropic", "text", "anthropic-text"],
    ["gemini", "text", "gemini-text"],
];

export async function loadKeyModels(apiKey: string, previous: ChannelModel[] = []) {
    const channel = { id: "yuanyu", name: "源语 API", baseUrl: source, groups: [] };
    const listed = await channels.listModels(channel, { id: "lookup", name: "lookup", apiKey, models: [] }, "openai");
    const existing = new Map(previous.map((model) => [model.name, model]));
    const models: ChannelModel[] = [];
    const unclassified: string[] = [];
    for (const { name, supportedEndpointTypes } of listed) {
        const saved = existing.get(name);
        const endpoint = endpointModels.find(([type]) => supportedEndpointTypes.includes(type));
        if (!endpoint) {
            if (saved) models.push(saved);
            else unclassified.push(name);
            continue;
        }
        const [, capability, scriptId] = endpoint;
        const legacyVideoScript = saved?.scriptId === "wan-video" || saved?.scriptId === "zhongkeyu-video";
        // Chat and Responses endpoints can also serve manually configured image or audio models.
        if (saved && ((capability === "text" && saved.capability !== "text") ||
            (saved.capability === capability && saved.scriptId && !(capability === "video" && legacyVideoScript)))) {
            models.push(saved);
        } else {
            models.push({ ...saved, name, capability, scriptId });
        }
    }
    return { models, unclassified };
}
export function StudioKeys() {
    const { t } = useTranslation();
    const groups = useConfigStore((state) => state.config.channels.find((channel) => channel.id === "yuanyu")?.groups);
    const [name, setName] = useState("");
    const [key, setKey] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const [success, setSuccess] = useState(false);
    const [refreshing, setRefreshing] = useState<string | null>(null);
    const [pending, setPending] = useState<(Awaited<ReturnType<typeof loadKeyModels>> & { group: ModelGroup; isNew: boolean }) | null>(null);
    const [choices, setChoices] = useState<Record<string, ModelCapability>>({});

    async function saveModels(group: ModelGroup, models: ChannelModel[], isNew: boolean) {
        const current = useConfigStore.getState().config.channels.find((channel) => channel.id === "yuanyu")?.groups ?? [];
        if (isNew && current.some((item) => item.apiKey === group.apiKey)) throw new Error("This key is already configured.");
        const next = { ...group, models };
        const groups = isNew ? [...current, next] : current.map((item) => item.id === group.id ? { ...item, models } : item);
        await updateChannels([{ id: "yuanyu", name: "源语 API", baseUrl: source, groups }]);
        if (isNew) { setName(""); setKey(""); setSuccess(true); }
    }

    async function addKey(event: FormEvent) {
        event.preventDefault();
        if (busy || refreshing || pending) return;
        setBusy(true); setError(""); setSuccess(false);
        let stage: "models" | "save" = "models";
        try {
            const result = await loadKeyModels(key.trim());
            if (!result.models.length && !result.unclassified.length) { setError(t("The model list request succeeded but returned no models.")); return; }
            stage = "save";
            const current = useConfigStore.getState().config.channels.find((channel) => channel.id === "yuanyu")?.groups ?? [];
            if (current.some((group) => group.apiKey === key.trim())) throw new Error("This key is already configured.");
            const group: ModelGroup = { id: crypto.randomUUID(), name: name.trim() || `Key ${current.length + 1}`, apiKey: key.trim(), models: [] };
            if (result.unclassified.length) {
                setChoices({});
                setPending({ ...result, group, isNew: true });
            } else {
                await saveModels(group, result.models, true);
            }
        } catch (failure) {
            const duplicate = failure instanceof Error && failure.message === "This key is already configured.";
            const code = duplicate ? "KEY_DUPLICATE" : failure instanceof ModelExecutionError ? failure.code : stage === "save" ? "KEY_STORAGE_FAILED" : "MODEL_LIST_FAILED";
            const message = duplicate ? t("This key is already configured.") : failure instanceof ModelExecutionError ? t(failure.message) : stage === "save" ? t("Could not save encrypted keys to the server. Check the connection and server encryption key.") : t("Connection failed. Check your API key, network, and model access.");
            let recorded = false;
            try {
                const response = await fetch("/api/configuration-errors", { method: "POST", headers: { "Content-Type": "application/json", "X-Requested-With": "YuanyuStudio" }, body: JSON.stringify({ code }) });
                recorded = response.ok;
            } catch { /* The original failure still needs to be visible when the server is offline. */ }
            setError(message + " " + t(recorded ? "The error was recorded on the server." : "The server could not record this error."));
        }
        finally { setBusy(false); }
    }
    async function removeKey(id: string) {
        setBusy(true); setError("");
        try {
            const current = useConfigStore.getState().config.channels.find((channel) => channel.id === "yuanyu");
            if (current) await updateChannels([{ ...current, groups: current.groups.filter((group) => group.id !== id) }]);
        } catch { setError(t("Could not save model settings. Please retry.")); }
        finally { setBusy(false); }
    }
    async function refreshKey(group: ModelGroup) {
        if (refreshing || busy || pending) return;
        setRefreshing(group.id); setError(""); setSuccess(false);
        try {
            const result = await loadKeyModels(group.apiKey, group.models);
            if (!result.models.length && !result.unclassified.length) { setError(t("The model list request succeeded but returned no models.")); return; }
            if (result.unclassified.length) {
                setChoices({});
                setPending({ ...result, group, isNew: false });
            } else {
                await saveModels(group, result.models, false);
            }
        } catch (failure) {
            setError(failure instanceof ModelExecutionError ? t(failure.message) : t("Connection failed. Check your API key, network, and model access."));
        } finally { setRefreshing(null); }
    }

    async function saveSelectedModels(event: FormEvent) {
        event.preventDefault();
        if (!pending || busy || pending.unclassified.some((name) => !Object.hasOwn(choices, name))) return;
        setBusy(true); setError("");
        try {
            const selected = pending.unclassified.map((name) => {
                const capability = choices[name];
                return { name, capability, scriptId: defaultScripts[capability] };
            });
            const models = [...pending.models, ...selected].sort((a, b) => a.name.localeCompare(b.name));
            await saveModels(pending.group, models, pending.isNew);
            setPending(null);
        } catch (failure) {
            setError(failure instanceof Error && failure.message === "This key is already configured."
                ? t("This key is already configured.") : t("Could not save model settings. Please retry."));
        } finally { setBusy(false); }
    }

    const controlsDisabled = busy || refreshing !== null || pending !== null;
    return <section className="studio-keys"><div className="studio-section-heading"><div><h2>{t("Your API keys")}</h2><p className="studio-muted">{t("Add multiple Yuanyu keys. Choose the key and model when generating.")}</p></div><Button variant="ghost" onClick={() => useConfigStore.getState().openConfigDialog(false, "builtin:preferences")}>{t("Configure models")}</Button></div>
        <form className="studio-key-form" onSubmit={addKey}><div className="studio-field"><Label htmlFor="key-name">{t("Key name")}</Label><Input id="key-name" value={name} onChange={(event) => setName(event.target.value)} disabled={controlsDisabled} /></div><div className="studio-field"><Label htmlFor="home-api-key">API Key</Label><Input id="home-api-key" type="password" autoComplete="off" spellCheck={false} required value={key} onChange={(event) => setKey(event.target.value)} disabled={controlsDisabled} aria-describedby="home-key-help" /></div><Button disabled={controlsDisabled}>{busy ? t("Loading…") : t("Add and load models")}</Button></form>
        {pending ? <form className="studio-key-list" onSubmit={saveSelectedModels}>
            <p className="studio-field-help">{t("Choose a type for models whose type could not be detected.")}</p>
            {pending.unclassified.map((name, index) => <div className="studio-key-row" key={name}>
                <Label htmlFor={`studio-model-type-${index}`} className="min-w-0 break-all">{name}</Label>
                <Select value={Object.hasOwn(choices, name) ? choices[name] : ""} disabled={busy}
                    onValueChange={(value) => {
                        const capability = modelCapabilities.find((type) => type === value);
                        if (capability) setChoices((current) => ({ ...current, [name]: capability }));
                    }}>
                    <SelectTrigger id={`studio-model-type-${index}`}><SelectValue placeholder={t("Choose model type")} /></SelectTrigger>
                    <SelectContent>{modelCapabilities.map((type) => <SelectItem key={type} value={type}>{t(capabilityLabels[type])}</SelectItem>)}</SelectContent>
                </Select>
            </div>)}
            <div className="flex gap-2">
                <Button disabled={busy || pending.unclassified.some((name) => !Object.hasOwn(choices, name))}>{t("Save models")}</Button>
                <Button type="button" variant="ghost" disabled={busy} onClick={() => { setPending(null); setError(""); }}>{t("Cancel")}</Button>
            </div>
        </form> : null}
        {success ? <p role="status" className="studio-notice">{t("Key configured. Choose your default models in Preferences.")}</p> : null}
        <p className="studio-field-help">{t("Calling protocols are included. Image and video generation require access to the corresponding models on your key.")}</p>
        <p id="home-key-help" className="studio-field-help">{t("Keys are encrypted on the server and available on your other devices after you sign in. Keep the server encryption key backed up; without it, saved API keys cannot be recovered.")}</p>{error ? <p role="alert" className="studio-error">{error}</p> : null}
        <div className="studio-key-list">{groups?.map((group) => <div className="studio-key-row" key={group.id}><strong>{group.name}</strong><span>{[...new Set(group.models.map((model) => t(capabilityLabels[model.capability])))].join(" · ")} · {group.models.length} {t("models")}</span><div><Button variant="ghost" disabled={controlsDisabled} onClick={() => void refreshKey(group)}>{refreshing === group.id ? t("Loading…") : t("Refresh models")}</Button><Button variant="ghost" disabled={controlsDisabled} onClick={() => void removeKey(group.id)}>{t("Remove key")}</Button></div></div>)}</div>
    </section>;
}
