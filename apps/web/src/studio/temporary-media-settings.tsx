import { useEffect, useState, type FormEvent } from "react";
import { Navigate } from "react-router-dom";
import { Button } from "@infinite-canvas/plugin-sdk/ui/button";
import { Input } from "@infinite-canvas/plugin-sdk/ui/input";
import { Label } from "@infinite-canvas/plugin-sdk/ui/label";
import { SettingsPasswordInput } from "@infinite-canvas/workbench/components/layout/settings-network-controls";
import { studioRequest, useStudioAccount } from "./cloud";
import { useTranslation } from "./i18n";

type HostingSettings = { enabled: boolean; publicUrl: string; lifetimeHours: number; cleanupMinutes: number; capacityMB: number; userCapacityMB: number };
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
            .then((value: HostingSettings) => { if (!controller.signal.aborted) setSettings(value); })
            .catch((cause) => { if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : "Request failed"); })
            .finally(() => { if (!controller.signal.aborted) setLoading(false); });
        return () => controller.abort();
    }, [account.user?.id, account.user?.admin]);

    async function save(event: FormEvent) {
        event.preventDefault();
        if (!settings || busy) return;
        setBusy(true); setError(""); setSaved(false);
        try {
            const response = await studioRequest("admin/temporary-media", { method: "PUT", body: JSON.stringify({ ...settings, currentPassword: password }) });
            setSettings(await response.json() as HostingSettings);
            setSaved(true);
        } catch (cause) { setError(cause instanceof Error ? cause.message : "Request failed"); }
        finally { setBusy(false); setPassword(""); }
    }

    if (account.loading) return <main className="studio-page"><p role="status">{t("Loading…")}</p></main>;
    if (!account.user?.admin) return <Navigate to="/" replace />;
    return <main className="studio-page">
        <header className="studio-page-heading"><div><h1>{t("Reference hosting")}</h1><p>{t("Users with their own object storage keep using it. Otherwise, local references are temporarily hosted by this server.")}</p></div></header>
        {loading ? <p role="status">{t("Loading…")}</p> : null}
        {error ? <p role="alert" className="studio-error mb-4">{t(error)}</p> : null}
        {saved ? <p role="status" className="studio-notice mb-4">{t("Hosting settings saved")}</p> : null}
        {settings ? <form className="studio-settings-panel studio-form max-w-2xl" onSubmit={save}>
            <fieldset disabled={busy} className="space-y-6">
                <label className="flex cursor-pointer items-center gap-3 text-sm"><input type="checkbox" className="workbench-checkbox size-4" checked={settings.enabled} onChange={(event) => { setSaved(false); setSettings({ ...settings, enabled: event.target.checked }); }} />{t("Enable temporary reference hosting")}</label>
                <div className="studio-field"><Label htmlFor="hosting-origin">{t("Public HTTPS origin")}</Label><Input id="hosting-origin" type="url" placeholder="https://studio.example.com" required={settings.enabled} value={settings.publicUrl} onChange={(event) => setSettings({ ...settings, publicUrl: event.target.value })} /><p className="studio-field-help">{t("The model provider must be able to reach this origin and its /api/temporary-media routes. Localhost is not accessible to the provider.")}</p></div>
                <div className="grid gap-5 sm:grid-cols-2">{numericFields.map(([field, label]) => <div className="studio-field" key={field}><Label htmlFor={`hosting-${field}`}>{t(label)}</Label><Input id={`hosting-${field}`} type="number" step={1} min={1} required={settings.enabled} value={settings[field] || ""} onChange={(event) => setSettings({ ...settings, [field]: Number(event.target.value) })} /></div>)}</div>
                <p className="studio-field-help">{t("Finished tasks release their temporary references. Unconfirmed submissions are retained until expiry. Cleanup continues after the browser closes; the interval also controls background task checks.")}</p>
                <p className="studio-field-help">{t("Temporary capacity is separate from cloud projects. Existing server upload size and free disk limits still apply. Files in user-owned object storage are not deleted.")}</p>
                <div className="studio-field"><Label htmlFor="hosting-admin-password">{t("Current administrator password")}</Label><SettingsPasswordInput id="hosting-admin-password" label={t("Password")} autoComplete="current-password" required value={password} onChange={(event) => setPassword(event.target.value)} /></div>
                <Button disabled={busy}>{t(busy ? "Loading…" : "Save settings")}</Button>
            </fieldset>
        </form> : null}
    </main>;
}
