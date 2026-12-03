import { useState, type FormEvent } from "react";
import { Button } from "@infinite-canvas/plugin-sdk/ui/button";
import { Input } from "@infinite-canvas/plugin-sdk/ui/input";
import { Label } from "@infinite-canvas/plugin-sdk/ui/label";
import { channels } from "@infinite-canvas/workbench/services/channels/runtime";
import { updateChannels, useConfigStore } from "@infinite-canvas/workbench/stores/use-config-store";
import { guessCapability } from "@infinite-canvas/workbench/lib/model-utils";
import type { ChannelModel, ModelGroup } from "@infinite-canvas/shared/channels";
import { ModelExecutionError } from "@infinite-canvas/shared/model-http";
import { useTranslation } from "./i18n";

export const source = "https://yuanyuapi.cyanyuu.com";

export async function loadKeyModels(apiKey: string, previous: ChannelModel[] = []) {
    const channel = { id: "yuanyu", name: "源语 API", baseUrl: source, groups: [] };
    const names = await channels.listModels(channel, { id: "lookup", name: "lookup", apiKey, models: [] }, "openai");
    const existing = new Map(previous.map((model) => [model.name, model]));
    return names.map((name): ChannelModel => {
        const saved = existing.get(name);
        const capability = guessCapability(name);
        if (saved && /^(?:wan-video|zhongkeyu-video)$/i.test(saved.scriptId || "") && /^wan3(?:\.0)?(?:-|$)/i.test(name)) {
            return { ...saved, scriptId: "openai-video" };
        }
        if (saved) return saved;
        return { name, capability, scriptId: capability === "text" ? "openai-chat-text" : `openai-${capability}` };
    });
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
    async function addKey(event: FormEvent) {
        event.preventDefault();
        if (busy) return;
        setBusy(true); setError(""); setSuccess(false);
        let stage: "models" | "save" = "models";
        try {
            const models = await loadKeyModels(key.trim());
            if (!models.length) { setError(t("The model list request succeeded but returned no models.")); return; }
            stage = "save";
            const current = useConfigStore.getState().config.channels.find((channel) => channel.id === "yuanyu")?.groups ?? [];
            if (current.some((group) => group.apiKey === key.trim())) throw new Error("This key is already configured.");
            const next: ModelGroup = { id: crypto.randomUUID(), name: name.trim() || `Key ${current.length + 1}`, apiKey: key.trim(), models };
            await updateChannels([{ id: "yuanyu", name: "源语 API", baseUrl: source, groups: [...current, next] }]);
            setName(""); setKey(""); setSuccess(true);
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
        if (refreshing) return;
        setRefreshing(group.id); setError("");
        try {
            const models = await loadKeyModels(group.apiKey, group.models);
            if (!models.length) { setError(t("The model list request succeeded but returned no models.")); return; }
            const channel = useConfigStore.getState().config.channels.find((item) => item.id === "yuanyu");
            if (channel) await updateChannels([{ ...channel, groups: channel.groups.map((item) => item.id === group.id ? { ...item, models } : item) }]);
        } catch (failure) {
            setError(failure instanceof ModelExecutionError ? t(failure.message) : t("Connection failed. Check your API key, network, and model access."));
        } finally { setRefreshing(null); }
    }
    return <section className="studio-keys"><div className="studio-section-heading"><div><h2>{t("Your API keys")}</h2><p className="studio-muted">{t("Add multiple Yuanyu keys. Choose the key and model when generating.")}</p></div><Button variant="ghost" onClick={() => useConfigStore.getState().openConfigDialog(false, "builtin:preferences")}>{t("Configure models")}</Button></div>
        <form className="studio-key-form" onSubmit={addKey}><div className="studio-field"><Label htmlFor="key-name">{t("Key name")}</Label><Input id="key-name" value={name} onChange={(event) => setName(event.target.value)} disabled={busy} /></div><div className="studio-field"><Label htmlFor="home-api-key">API Key</Label><Input id="home-api-key" type="password" autoComplete="off" spellCheck={false} required value={key} onChange={(event) => setKey(event.target.value)} disabled={busy} aria-describedby="home-key-help" /></div><Button disabled={busy}>{busy ? t("Loading…") : t("Add and load models")}</Button></form>
        {success ? <p role="status" className="studio-notice">{t("Key configured. Choose your default models in Preferences.")}</p> : null}
        <p className="studio-field-help">{t("Calling protocols are included. Image and video generation require access to the corresponding models on your key.")}</p>
        <p id="home-key-help" className="studio-field-help">{t("Keys are encrypted on the server and available on your other devices after you sign in. Keep the server encryption key backed up; without it, saved API keys cannot be recovered.")}</p>{error ? <p role="alert" className="studio-error">{error}</p> : null}
        <div className="studio-key-list">{groups?.map((group) => <div className="studio-key-row" key={group.id}><strong>{group.name}</strong><span>{[...new Set(group.models.map((model) => t({ text: "Text", image: "Image", video: "Video", audio: "Audio" }[model.capability])))].join(" · ")} · {group.models.length} {t("models")}</span><div><Button variant="ghost" disabled={busy || refreshing !== null} onClick={() => void refreshKey(group)}>{refreshing === group.id ? t("Loading…") : t("Refresh models")}</Button><Button variant="ghost" disabled={busy || refreshing !== null} onClick={() => void removeKey(group.id)}>{t("Remove key")}</Button></div></div>)}</div>
    </section>;
}
