import { useEffect, useState, type FormEvent } from "react";
import { Navigate } from "react-router-dom";
import { Button } from "@infinite-canvas/plugin-sdk/ui/button";
import { Input } from "@infinite-canvas/plugin-sdk/ui/input";
import { Label } from "@infinite-canvas/plugin-sdk/ui/label";
import { SettingsPasswordInput } from "@infinite-canvas/workbench/components/layout/settings-network-controls";
import { studioRequest, useStudioAccount } from "./cloud";
import { useTranslation } from "./i18n";

export default function ModelAPISettings() {
    const { t } = useTranslation();
    const account = useStudioAccount();
    const [url, setUrl] = useState("");
    const [password, setPassword] = useState("");
    const [loading, setLoading] = useState(true);
    const [busy, setBusy] = useState(false);
    const [message, setMessage] = useState("");
    useEffect(() => { if (!account.user?.admin) return; void studioRequest("admin/model-api").then((r) => r.json()).then((v: { url: string }) => setUrl(v.url)).finally(() => setLoading(false)); }, [account.user?.admin]);
    async function save(event: FormEvent) { event.preventDefault(); setBusy(true); setMessage(""); try { const response = await studioRequest("admin/model-api", { method: "PUT", body: JSON.stringify({ url, currentPassword: password }) }); setUrl((await response.json()).url); setMessage(t("Model API settings saved")); } catch (error) { setMessage(error instanceof Error ? error.message : t("Request failed")); } finally { setBusy(false); setPassword(""); } }
    if (account.loading) return <main className="studio-page"><p role="status">{t("Loading…")}</p></main>;
    if (!account.user?.admin) return <Navigate to="/" replace />;
    return <main className="studio-page"><header className="studio-page-heading"><div><h1>{t("Model API")}</h1><p>{t("Configure the upstream address used by server model requests.")}</p></div></header>{loading ? <p role="status">{t("Loading…")}</p> : <form className="studio-settings-panel studio-form max-w-2xl space-y-6" onSubmit={save}><div className="studio-field"><Label htmlFor="model-api-url">{t("API address")}</Label><Input id="model-api-url" type="url" required value={url} onChange={(event) => setUrl(event.target.value)} placeholder="https://yuanyuapi.cyanyuu.com" /><p className="studio-field-help">{t("The current address is used as the default value.")}</p></div><div className="studio-field"><Label htmlFor="model-api-password">{t("Current administrator password")}</Label><SettingsPasswordInput id="model-api-password" label={t("Password")} autoComplete="current-password" required value={password} onChange={(event) => setPassword(event.target.value)} /></div>{message ? <p role="status" className="studio-notice">{t(message)}</p> : null}<Button disabled={busy}>{t("Save settings")}</Button></form>}</main>;
}
