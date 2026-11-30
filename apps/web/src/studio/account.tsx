import { useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { Button } from "@infinite-canvas/plugin-sdk/ui/button";
import { Input } from "@infinite-canvas/plugin-sdk/ui/input";
import { Label } from "@infinite-canvas/plugin-sdk/ui/label";
import { SettingsPasswordInput } from "@infinite-canvas/workbench/components/layout/settings-network-controls";
import { logoutStudio, studioRequest, useStudioAccount } from "./cloud";
import { useTranslation } from "./i18n";

export default function StudioAccount() {
    const { t } = useTranslation();
    const account = useStudioAccount();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const [linking, setLinking] = useState(false);
    const [verification, setVerification] = useState(false);
    const [currentPassword, setCurrentPassword] = useState("");
    const [username, setUsername] = useState("");
    const [password, setPassword] = useState("");
    const [code, setCode] = useState("");

    async function linkAccount(event: FormEvent) {
        event.preventDefault();
        setBusy(true);
        setError("");
        try {
            const response = await studioRequest(verification ? "account/link/yuanyu/verify" : "account/link/yuanyu", {
                method: "POST",
                body: JSON.stringify(verification ? { code } : { currentPassword, username, password }),
            });
            const result = await response.json() as { verificationRequired?: boolean };
            setPassword("");
            setCurrentPassword("");
            if (result.verificationRequired) { setVerification(true); return; }
            location.reload();
        } catch (failure) { setError(t(failure instanceof Error ? failure.message : "Request failed")); }
        finally { setBusy(false); }
    }
    return <main className="studio-page studio-account">
        <header className="studio-page-heading"><div><h1>{t("Account")}</h1><p>{t(account.user?.provider === "local" ? "Studio account" : "Sign in with your Yuanyu API account")}</p></div></header>
        <section className="studio-settings-row">
            <div className="studio-settings-copy"><h2>{t("Your account, your workspace")}</h2><p>{t("Projects, assets, history and API keys are separated by account. Local data stays on this device unless you enable cloud sync.")}</p></div>
            <div className="studio-settings-panel">
                <p className="studio-account-email">{account.user?.displayName || account.user?.username}</p>
                <p className="studio-muted">{account.user?.email}</p>
                <div className="studio-actions">
                    <Button asChild><Link to="/cloud">{t("Manage cloud projects")}</Link></Button>
                    <Button variant="outline" disabled={busy} onClick={async () => {
                        setBusy(true);
                        setError("");
                        try { await logoutStudio(); }
                        catch (failure) { setError(t(failure instanceof Error ? failure.message : "Request failed")); }
                        finally { setBusy(false); }
                    }}>{t("Sign out")}</Button>
                </div>
                {account.user?.provider === "yuanyu" ? <p className="studio-field-help"><a href="https://yuanyuapi.cyanyuu.com/console/personal" target="_blank" rel="noreferrer">{t("Manage your account at Yuanyu API")}</a></p> : null}
                {account.user?.provider === "local" ? <div className="studio-account-link">
                    <h2>{t("Yuanyu API account")}</h2>
                    {account.user.yuanyuLinked ? <p className="studio-muted">{t("Linked account")}: {account.user.yuanyuUsername}</p> : <>
                        <p className="studio-muted">{t("Link a Yuanyu API account to use either sign-in method for this same Studio account. Existing cloud projects stay separate.")}</p>
                        {!linking ? <Button variant="outline" onClick={() => setLinking(true)}>{t("Link Yuanyu API account")}</Button> : <form className="studio-form" onSubmit={linkAccount}>
                            {verification ? <div className="studio-field"><Label htmlFor="link-code">{t("Authentication code")}</Label><Input id="link-code" autoComplete="one-time-code" required value={code} onChange={(event) => setCode(event.target.value)} /></div> : <>
                                <div className="studio-field"><Label htmlFor="link-local-password">{t("Current Studio password")}</Label><SettingsPasswordInput id="link-local-password" label={t("Password")} autoComplete="current-password" required value={currentPassword} onChange={(event) => setCurrentPassword(event.target.value)} /></div>
                                <div className="studio-field"><Label htmlFor="link-yuanyu-username">{t("Yuanyu username")}</Label><Input id="link-yuanyu-username" autoComplete="username" required value={username} onChange={(event) => setUsername(event.target.value)} /></div>
                                <div className="studio-field"><Label htmlFor="link-yuanyu-password">{t("Yuanyu account password")}</Label><SettingsPasswordInput id="link-yuanyu-password" label={t("Password")} autoComplete="current-password" required value={password} onChange={(event) => setPassword(event.target.value)} /></div>
                            </>}
                            <div className="studio-actions"><Button disabled={busy}>{busy ? t("Loading…") : t(verification ? "Verify and link account" : "Verify and link")}</Button><Button type="button" variant="ghost" disabled={busy} onClick={() => { setLinking(false); setVerification(false); setCurrentPassword(""); setPassword(""); setCode(""); }}>{t("Cancel")}</Button></div>
                        </form>}
                    </>}
                </div> : null}
                {error ? <p role="alert" className="studio-error">{error}</p> : null}
            </div>
        </section>
    </main>;
}
