import { useEffect, useState, type FormEvent } from "react";
import { Navigate } from "react-router-dom";
import { Button } from "@infinite-canvas/plugin-sdk/ui/button";
import { Input } from "@infinite-canvas/plugin-sdk/ui/input";
import { Label } from "@infinite-canvas/plugin-sdk/ui/label";
import { SettingsPasswordInput } from "@infinite-canvas/workbench/components/layout/settings-network-controls";
import { studioRequest, useStudioAccount } from "./cloud";
import { useTranslation } from "./i18n";

type HostingSettings = { enabled: boolean; storageMode: "local" | "s3" | "remote"; publicUrl: string; remoteApiUrl: string; endpoint: string; region: string; bucket: string; publicBaseUrl: string; forcePathStyle: boolean; objectPrefix: string; credentialsConfigured: boolean; accessKeyId: string; secretAccessKey: string; lifetimeHours: number; cleanupMinutes: number; capacityMB: number; userCapacityMB: number };
function normalizeHostingSettings(value: Partial<HostingSettings>): HostingSettings {
    return {
        enabled: Boolean(value.enabled),
        storageMode: value.storageMode === "s3" ? "s3" : value.storageMode === "remote" ? "remote" : "local",
        publicUrl: value.publicUrl ?? "",
        remoteApiUrl: value.remoteApiUrl ?? "",
        endpoint: value.endpoint ?? "",
        region: value.region ?? "",
        bucket: value.bucket ?? "",
        publicBaseUrl: value.publicBaseUrl ?? "",
        forcePathStyle: Boolean(value.forcePathStyle),
        objectPrefix: value.objectPrefix ?? "",
        credentialsConfigured: Boolean(value.credentialsConfigured),
        accessKeyId: "",
        secretAccessKey: "",
        lifetimeHours: value.lifetimeHours ?? 0,
        cleanupMinutes: value.cleanupMinutes ?? 0,
        capacityMB: value.capacityMB ?? 0,
        userCapacityMB: value.userCapacityMB ?? 0,
    };
}
const numericFields = [
    ["lifetimeHours", "Reference lifetime (hours)"],
    ["cleanupMinutes", "Task check and cleanup interval (minutes)"],
    ["capacityMB", "Total temporary capacity (MiB)"],
    ["userCapacityMB", "Temporary capacity per account (MiB)"],
] as const;

export default function TemporaryMediaSettings() {
    const { t } = useTranslation();
    const account = useStudioAccount();
    const [settings, setSettings] = useState<HostingSettings | null>(null);
    const [loading, setLoading] = useState(true);
    const [busy, setBusy] = useState(false);
    const [password, setPassword] = useState("");
    const [error, setError] = useState("");
    const [saved, setSaved] = useState(false);

    useEffect(() => {
        if (!account.user?.admin) return;
        const controller = new AbortController();
        void studioRequest("admin/temporary-media", { signal: controller.signal })
            .then((response) => response.json())
            .then((value: HostingSettings) => { if (!controller.signal.aborted) setSettings(normalizeHostingSettings(value)); })
            .catch((cause) => { if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : "Request failed"); })
            .finally(() => { if (!controller.signal.aborted) setLoading(false); });
        return () => controller.abort();
    }, [account.user?.id, account.user?.admin]);

    async function save(event: FormEvent) {
        event.preventDefault();
        if (!settings || busy) return;
        setBusy(true); setError(""); setSaved(false);
        try {
            const response = await studioRequest("admin/temporary-media", { method: "PUT", body: JSON.stringify({ ...settings, accessKeyId: settings.accessKeyId, secretAccessKey: settings.secretAccessKey, currentPassword: password }) });
            setSettings(normalizeHostingSettings(await response.json() as HostingSettings));
            setSaved(true);
        } catch (cause) { setError(cause instanceof Error ? cause.message : "Request failed"); }
        finally { setBusy(false); setPassword(""); }
    }

    if (account.loading) return <main className="studio-page"><p role="status">{t("Loading…")}</p></main>;
    if (!account.user?.admin) return <Navigate to="/" replace />;
    const currentOrigin = window.location.origin;
    return <main className="studio-page">
        <header className="studio-page-heading"><div><h1>{t("Reference hosting")}</h1><p>{t("Users with their own object storage keep using it. Otherwise, local references are temporarily hosted by this server.")}</p></div></header>
        {loading ? <p role="status">{t("Loading…")}</p> : null}
        {error ? <p role="alert" className="studio-error mb-4">{t(error)}</p> : null}
        {saved ? <p role="status" className="studio-notice mb-4">{t("Hosting settings saved")}</p> : null}
        {settings ? <form className="studio-settings-panel studio-form max-w-2xl" onSubmit={save}>
            <fieldset disabled={busy} className="space-y-6">
                <label className="flex cursor-pointer items-center gap-3 text-sm"><input type="checkbox" className="workbench-checkbox size-4" checked={settings.enabled} onChange={(event) => { setSaved(false); setSettings({ ...settings, enabled: event.target.checked }); }} />{t("Enable temporary reference hosting")}</label>
                <div className="studio-field"><Label htmlFor="hosting-mode">{t("Temporary storage mode")}</Label><select id="hosting-mode" className="studio-settings-select" value={settings.storageMode} onChange={(event) => setSettings({ ...settings, storageMode: event.target.value as "local" | "s3" | "remote" })}><option value="local">{t("This server")}</option><option value="remote">{t("Remote site API")}</option><option value="s3">{t("Custom object storage")}</option></select></div>
                {settings.storageMode === "remote" ? <div className="studio-field"><Label htmlFor="hosting-remote-api">{t("Site API upload address")}</Label><Input id="hosting-remote-api" type="url" required={settings.enabled} value={settings.remoteApiUrl} onChange={(event) => setSettings({ ...settings, remoteApiUrl: event.target.value })} placeholder="https://yuanyuvideos.cyanyuu.com" /><p className="studio-field-help">{t("The remote site must use the same TEMPORARY_MEDIA_SERVICE_KEY. Its public URL is used for model downloads.")}</p></div> : null}
                {settings.storageMode === "local" ? <div className="studio-field"><Label htmlFor="hosting-origin">{t("Public HTTPS origin")}</Label><Input id="hosting-origin" type="url" placeholder="https://studio.example.com" required={settings.enabled} value={settings.publicUrl} onChange={(event) => setSettings({ ...settings, publicUrl: event.target.value })} /><p className="studio-field-help">{t("The model provider must be able to reach this origin and its /api/temporary-media routes. Localhost is not accessible to the provider.")}</p><p className="studio-field-help">{t("Uploads are written by this site's API and served from its /data/temporary-media directory. Use the public HTTPS origin of this same deployment; do not point it at another environment.")}</p><p className="studio-field-help">{t("Current site origin")}: <code>{currentOrigin}</code><br />{t("Temporary upload route")}: <code>{currentOrigin}/api/temporary-media/&lt;batch&gt;</code></p></div> : settings.storageMode === "s3" ? <div className="grid gap-5 sm:grid-cols-2">{(["endpoint", "region", "bucket", "publicBaseUrl", "objectPrefix"] as const).map((field) => <div className="studio-field" key={field}><Label htmlFor={`hosting-${field}`}>{t(field === "publicBaseUrl" ? "Public object URL" : field === "objectPrefix" ? "Object path prefix" : field === "endpoint" ? "S3 endpoint" : field === "region" ? "Storage region" : "Bucket")}</Label><Input id={`hosting-${field}`} type={field === "publicBaseUrl" ? "url" : "text"} required={settings.enabled} value={settings[field]} onChange={(event) => setSettings({ ...settings, [field]: event.target.value })} /></div>)}<div className="studio-field"><Label htmlFor="hosting-access-key">{t("Access Key ID")}</Label><Input id="hosting-access-key" autoComplete="off" value={settings.accessKeyId} placeholder={settings.credentialsConfigured ? t("Configured; leave blank to keep") : ""} onChange={(event) => setSettings({ ...settings, accessKeyId: event.target.value })} /></div><div className="studio-field"><Label htmlFor="hosting-secret-key">{t("Secret Access Key")}</Label><SettingsPasswordInput id="hosting-secret-key" label={t("Secret Access Key")} autoComplete="new-password" value={settings.secretAccessKey} onChange={(event) => setSettings({ ...settings, secretAccessKey: event.target.value })} /></div><label className="flex cursor-pointer items-center gap-3 text-sm sm:col-span-2"><input type="checkbox" className="workbench-checkbox size-4" checked={settings.forcePathStyle} onChange={(event) => setSettings({ ...settings, forcePathStyle: event.target.checked })} />{t("Include bucket in object URL path")}</label></div> : null}
                <div className="grid gap-5 sm:grid-cols-2">{numericFields.map(([field, label]) => <div className="studio-field" key={field}><Label htmlFor={`hosting-${field}`}>{t(label)}</Label><Input id={`hosting-${field}`} type="number" step={1} min={1} required={settings.enabled} value={settings[field] || ""} onChange={(event) => setSettings({ ...settings, [field]: Number(event.target.value) })} /></div>)}</div>
                <p className="studio-field-help">{t("Finished tasks release their temporary references. Unconfirmed submissions are retained until expiry. Cleanup continues after the browser closes; the interval also controls background task checks.")}</p>
                <p className="studio-field-help">{t("Temporary capacity is separate from cloud projects. Existing server upload size and free disk limits still apply. Files in user-owned object storage are not deleted.")}</p>
                <div className="studio-field"><Label htmlFor="hosting-admin-password">{t("Current administrator password")}</Label><SettingsPasswordInput id="hosting-admin-password" label={t("Password")} autoComplete="current-password" required value={password} onChange={(event) => setPassword(event.target.value)} /></div>
                <Button disabled={busy}>{t(busy ? "Loading…" : "Save settings")}</Button>
            </fieldset>
        </form> : null}
    </main>;
}
