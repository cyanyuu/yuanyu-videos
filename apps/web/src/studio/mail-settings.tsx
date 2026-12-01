import { useEffect, useState, type FormEvent } from "react";
import { Navigate } from "react-router-dom";
import { Button } from "@infinite-canvas/plugin-sdk/ui/button";
import { Input } from "@infinite-canvas/plugin-sdk/ui/input";
import { Label } from "@infinite-canvas/plugin-sdk/ui/label";
import { RadioGroup, RadioGroupItem } from "@infinite-canvas/plugin-sdk/ui/radio-group";
import { SettingsPasswordInput } from "@infinite-canvas/workbench/components/layout/settings-network-controls";
import { studioRequest, useStudioAccount } from "./cloud";
import { useTranslation } from "./i18n";

type MailSettings = {
    host: string;
    port: string;
    security: "tls" | "starttls";
    username: string;
    from: string;
    passwordConfigured: boolean;
};

export default function StudioMailSettings() {
    const { t } = useTranslation();
    const account = useStudioAccount();
    const [settings, setSettings] = useState<MailSettings | null>(null);
    const [loading, setLoading] = useState(true);
    const [busy, setBusy] = useState<"save" | "test" | null>(null);
    const [password, setPassword] = useState("");
    const [currentPassword, setCurrentPassword] = useState("");
    const [recipient, setRecipient] = useState("");
    const [error, setError] = useState("");
    const [notice, setNotice] = useState("");
    const [reload, setReload] = useState(0);

    useEffect(() => {
        if (!account.user?.admin) return;
        const controller = new AbortController();
        setLoading(true);
        setError("");
        setSettings(null);
        setPassword("");
        setCurrentPassword("");
        void studioRequest("admin/mail", { signal: controller.signal })
            .then((response) => response.json())
            .then((value: MailSettings) => {
                if (!controller.signal.aborted) setSettings(value);
            })
            .catch((cause) => {
                if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : "Request failed");
            })
            .finally(() => {
                if (!controller.signal.aborted) setLoading(false);
            });
        return () => controller.abort();
    }, [account.user?.id, account.user?.admin, reload]);

    async function submit(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();
        if (!settings || busy) return;
        const submitter = (event.nativeEvent as SubmitEvent).submitter as HTMLButtonElement | null;
        const action = submitter?.value === "test" ? "test" : "save";
        setError("");
        setNotice("");
        if (action === "test" && !recipient.trim()) {
            setError("Enter a valid test email address");
            return;
        }
        setBusy(action);
        try {
            const response = await studioRequest(action === "test" ? "admin/mail/test" : "admin/mail", {
                method: action === "test" ? "POST" : "PUT",
                body: JSON.stringify({ ...settings, password, currentPassword, recipient }),
            });
            if (action === "save") {
                setSettings(await response.json() as MailSettings);
                setPassword("");
                setNotice("Mail settings saved and applied");
            } else {
                setNotice("Test email accepted by the SMTP server");
            }
        } catch (cause) {
            setError(cause instanceof Error ? cause.message : "Request failed");
        } finally {
            setBusy(null);
            setCurrentPassword("");
        }
    }

    if (account.loading) return <main className="studio-page"><p role="status">{t("Loading…")}</p></main>;
    if (!account.user?.admin) return <Navigate to="/" replace />;

    return <main className="studio-page">
        <header className="studio-page-heading">
            <div><h1>{t("Email settings")}</h1><p>{t("Configure email delivery for Studio registration and password recovery.")}</p></div>
        </header>
        {loading ? <p role="status">{t("Loading…")}</p> : null}
        {error ? <p role="alert" className="studio-error mb-4">{t(error)}</p> : null}
        {notice ? <p role="status" className="studio-notice mb-4">{t(notice)}</p> : null}
        {!loading && !settings ? <Button variant="outline" onClick={() => setReload((value) => value + 1)}>{t("Retry")}</Button> : null}
        {settings ? <form onSubmit={submit} className="max-w-4xl" onChange={() => setNotice("")}>
            <fieldset disabled={busy !== null} className="studio-settings-panel space-y-6">
                <h2>{t("SMTP delivery")}</h2>
                <div className="grid gap-5 sm:grid-cols-2">
                    <div className="studio-field">
                        <Label htmlFor="smtp-host">{t("SMTP host")}</Label>
                        <Input id="smtp-host" placeholder="smtp.qq.com" autoComplete="off" required value={settings.host} onChange={(event) => setSettings({ ...settings, host: event.target.value })} />
                    </div>
                    <div className="studio-field">
                        <Label htmlFor="smtp-port">{t("SMTP port")}</Label>
                        <Input id="smtp-port" inputMode="numeric" pattern="[0-9]+" required aria-describedby="smtp-port-help" value={settings.port} onChange={(event) => setSettings({ ...settings, port: event.target.value })} />
                        <p id="smtp-port-help" className="studio-field-help">{t("SSL/TLS commonly uses port 465; STARTTLS commonly uses port 587.")}</p>
                    </div>
                </div>
                <div className="studio-field">
                    <Label id="smtp-security-label">{t("SMTP encryption")}</Label>
                    <RadioGroup aria-labelledby="smtp-security-label" aria-describedby="smtp-security-help" value={settings.security} disabled={busy !== null} onValueChange={(value) => {
                        if (value === "tls" || value === "starttls") setSettings({ ...settings, security: value });
                    }} className="flex flex-wrap gap-x-8 gap-y-3">
                        <div className="flex items-center gap-2"><RadioGroupItem id="smtp-tls" value="tls" /><Label htmlFor="smtp-tls">SSL/TLS</Label></div>
                        <div className="flex items-center gap-2"><RadioGroupItem id="smtp-starttls" value="starttls" /><Label htmlFor="smtp-starttls">STARTTLS</Label></div>
                    </RadioGroup>
                    <p id="smtp-security-help" className="studio-field-help">{t("SMTP connections verify certificates and require encrypted transport.")}</p>
                </div>
                <div className="grid gap-5 sm:grid-cols-2">
                    <div className="studio-field">
                        <Label htmlFor="smtp-username">{t("SMTP username")}</Label>
                        <Input id="smtp-username" autoComplete="off" value={settings.username} onChange={(event) => setSettings({ ...settings, username: event.target.value })} />
                    </div>
                    <div className="studio-field">
                        <Label htmlFor="smtp-from">{t("Sender address")}</Label>
                        <Input id="smtp-from" placeholder="Yuanyu Studio <noreply@example.com>" required value={settings.from} onChange={(event) => setSettings({ ...settings, from: event.target.value })} />
                    </div>
                </div>
                <div className="studio-field">
                    <Label htmlFor="smtp-password">{t("SMTP password or authorization code")}</Label>
                    <SettingsPasswordInput id="smtp-password" label={t("SMTP password or authorization code")} autoComplete="new-password" aria-describedby="smtp-password-help" placeholder={t(settings.passwordConfigured ? "Configured; leave blank to keep the saved credential" : "Enter the authorization code from your email provider")} value={password} onChange={(event) => setPassword(event.target.value)} />
                    <p id="smtp-password-help" className="studio-field-help">{t("Credentials are encrypted on the server and never returned. Enter a new credential when changing the host or username.")}</p>
                </div>
                <div className="grid gap-5 sm:grid-cols-2">
                    <div className="studio-field">
                        <Label htmlFor="smtp-admin-password">{t("Current administrator password")}</Label>
                        <SettingsPasswordInput id="smtp-admin-password" label={t("Password")} autoComplete="current-password" required value={currentPassword} onChange={(event) => setCurrentPassword(event.target.value)} />
                    </div>
                    <div className="studio-field">
                        <Label htmlFor="smtp-recipient">{t("Test recipient")}</Label>
                        <Input id="smtp-recipient" type="email" value={recipient} aria-describedby="smtp-test-help" onChange={(event) => setRecipient(event.target.value)} />
                    </div>
                </div>
                <p id="smtp-test-help" className="studio-field-help">{t("Test the current form without saving. A successful test means the SMTP server accepted the email; check the recipient inbox and spam folder.")}</p>
                <div className="flex flex-wrap gap-3">
                    <Button type="submit" value="save" disabled={busy !== null}>{t(busy === "save" ? "Saving…" : "Save settings")}</Button>
                    <Button type="submit" value="test" variant="outline" disabled={busy !== null}>{t(busy === "test" ? "Sending…" : "Send test email")}</Button>
                </div>
            </fieldset>
        </form> : null}
    </main>;
}
