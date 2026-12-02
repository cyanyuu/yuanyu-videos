import { useEffect, useState, type FormEvent } from "react";
import { createRoot } from "react-dom/client";
import { Button } from "@infinite-canvas/plugin-sdk/ui/button";
import { Input } from "@infinite-canvas/plugin-sdk/ui/input";
import { Label } from "@infinite-canvas/plugin-sdk/ui/label";
import { ArrowRight, Image, LoaderCircle, Moon, ShieldCheck, Sun, Type, Video, PanelsTopLeft } from "lucide-react";
import { SettingsPasswordInput } from "@infinite-canvas/workbench/components/layout/settings-network-controls";
import { useThemeStore } from "@infinite-canvas/workbench/stores/use-theme-store";
import { useTranslation } from "./i18n";
import "@infinite-canvas/workbench/styles/app.css";
import "./studio.css";
import styles from "./sign-in.module.css";

export function showSignIn() {
    createRoot(document.getElementById("root")!).render(<StudioSignIn />);
}

export function showInitialSetup() {
    createRoot(document.getElementById("root")!).render(<InitialSetup />);
}

function InitialSetup() {
    const { t } = useTranslation();
    const theme = useThemeStore((state) => state.baseTheme);
    const [username, setUsername] = useState("");
    const [password, setPassword] = useState("");
    const [confirmation, setConfirmation] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    async function submit(event: FormEvent) {
        event.preventDefault();
        if (busy) return;
        setBusy(true);
        setError("");
        try {
            const response = await fetch("/api/setup", {
                method: "POST",
                credentials: "same-origin",
                headers: { "Content-Type": "application/json", "X-Requested-With": "YuanyuStudio" },
                body: JSON.stringify({ username, password, confirmPassword: confirmation }),
            });
            const result = await response.json();
            setPassword("");
            setConfirmation("");
            if (!response.ok) throw new Error(result.error || "Request failed");
            location.replace("/");
        } catch (failure) {
            setError(t(failure instanceof Error ? failure.message : "Request failed"));
        } finally { setBusy(false); }
    }

    return <div className={theme === "dark" ? "dark" : undefined}>
        <div className={`studio-shell ${styles.page}`}>
            <main className={styles.frame}>
                <section className={styles.introduction}>
                    <div className={styles.brand}><svg viewBox="0 0 32 32" aria-hidden="true"><path d="M5 7h8v8H5zM19 7h8v8h-8zM5 21h8v4H5zM19 21h8v4h-8z" fill="currentColor"/><path d="M9 15v6m14-6v6M13 11h6" stroke="currentColor" strokeWidth="2"/></svg><span>{t("Yuanyu Studio")}<small>Infinite canvas</small></span></div>
                    <div className={styles.story}><h2>{t("Set up your workspace.")}<br/><span>{t("Start with your admin account.")}</span></h2><p>{t("Create the first administrator before opening your creative workspace.")}</p></div>
                    <div className={styles.introFooter}><span>{t("One-time initial setup")}</span><ShieldCheck size={16}/></div>
                </section>
                <section className={styles.signIn} aria-labelledby="studio-setup-title">
                    <div className={styles.formContent}>
                        <header className={styles.heading}><span className={styles.welcome}>{t("First-run setup")}</span><h1 id="studio-setup-title">{t("Create administrator")}</h1><p>{t("This account will manage users and workspace access.")}</p></header>
                        <form className={styles.form} onSubmit={submit}>
                            <div className={styles.field}><Label htmlFor="setup-username">{t("Administrator username")}</Label><Input id="setup-username" autoComplete="username" minLength={3} maxLength={64} pattern="[A-Za-z0-9._-]+" required disabled={busy} value={username} onChange={(event) => setUsername(event.target.value)} /><p className={styles.help}>{t("Use 3–64 letters, numbers, dots, underscores, or hyphens.")}</p></div>
                            <div className={styles.field}><Label htmlFor="setup-password">{t("Password")}</Label><SettingsPasswordInput id="setup-password" label={t("Password")} autoComplete="new-password" minLength={8} maxLength={128} required disabled={busy} value={password} onChange={(event) => setPassword(event.target.value)} /><p className={styles.help}>{t("Use 8–128 characters with letters, numbers, and symbols.")}</p></div>
                            <div className={styles.field}><Label htmlFor="setup-confirmation">{t("Confirm password")}</Label><SettingsPasswordInput id="setup-confirmation" label={t("Confirm password")} autoComplete="new-password" minLength={8} maxLength={128} required disabled={busy} value={confirmation} onChange={(event) => setConfirmation(event.target.value)} /></div>
                            {error ? <p role="alert" className={styles.error}>{error}</p> : null}
                            <Button type="submit" className={styles.submit} disabled={busy} aria-busy={busy}>{busy ? <><LoaderCircle size={17} className="animate-spin"/>{t("Loading…")}</> : <>{t("Initialize workspace")}<ArrowRight size={17}/></>}</Button>
                        </form>
                        <div className={styles.security}><ShieldCheck size={17}/><p>{t("The administrator signs in with a username; email is optional. Configure SMTP later for local registration and recovery.")}</p></div>
                    </div>
                </section>
            </main>
        </div>
    </div>;
}

function StudioSignIn() {
    const { t } = useTranslation();
    const theme = useThemeStore((state) => state.baseTheme);
    const [provider, setProvider] = useState<"local" | "yuanyu">("local");
    const [mode, setMode] = useState<"login" | "register" | "verify" | "forgot" | "reset">(() => {
        const action = new URLSearchParams(location.hash.slice(1)).get("action");
        return action === "verify" || action === "reset" ? action : "login";
    });
    const [token, setToken] = useState(() => new URLSearchParams(location.hash.slice(1)).get("token") ?? "");
    const [notice, setNotice] = useState("");
    useEffect(() => { if (location.hash) history.replaceState(null, "", location.pathname + location.search); }, []);
    const [username, setUsername] = useState("");
    const [password, setPassword] = useState("");
    const [code, setCode] = useState("");
    const [verification, setVerification] = useState(false);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    async function submit(event: FormEvent) {
        event.preventDefault();
        if (busy) return;
        setBusy(true);
        setError("");
        setNotice("");
        try {
            const action = provider === "yuanyu" ? verification ? "verify" : "login" : `local/${mode}`;
            const payload = provider === "yuanyu" ? verification ? { code } : { username, password } : mode === "verify" ? { token } : mode === "reset" ? { token, password } : mode === "forgot" ? { email: username } : { email: username, password };
            const response = await fetch(`/api/auth/${action}`, {
                method: "POST",
                credentials: "same-origin",
                headers: { "Content-Type": "application/json", "X-Requested-With": "YuanyuStudio" },
                body: JSON.stringify(payload),
            });
            const result = await response.json();
            setPassword("");
            setCode("");
            if (!response.ok) {
                setVerification(false);
                throw new Error(result.error || "Request failed");
            }
            if (result.verificationRequired) {
                setVerification(true);
                return;
            }
            if (provider === "local" && mode !== "login") {
                if (mode === "register" || mode === "forgot") {
                    setMode(mode === "register" ? "verify" : "reset");
                    setNotice(t("If eligible, a verification email has been sent. Open the link in your email to continue."));
                } else {
                    setToken("");
                    setMode("login");
                    setNotice(t("Account updated; please sign in"));
                }
                return;
            }
            location.replace("/");
        } catch (failure) {
            setError(t(failure instanceof Error ? failure.message : "Request failed"));
        } finally { setBusy(false); }
    }

    const changeMode = (next: typeof mode) => { setMode(next); setPassword(""); setToken(""); setError(""); setNotice(""); };
    const titles = { login: t("Welcome back"), register: t("Create an account"), verify: t("Verify your email"), forgot: t("Forgot password"), reset: t("Reset password") };
    const emailField = provider === "local" && ["login", "register", "forgot"].includes(mode);
    const passwordField = provider === "yuanyu" || ["login", "register", "reset"].includes(mode);

    return <div className={theme === "dark" ? "dark" : undefined}>
        <div className={`studio-shell ${styles.page}`}>
            <main className={styles.frame}>
                <section className={styles.introduction} aria-labelledby="studio-intro-title">
                    <div className={styles.brand}>
                        <svg viewBox="0 0 32 32" aria-hidden="true"><path d="M5 7h8v8H5zM19 7h8v8h-8zM5 21h8v4H5zM19 21h8v4h-8z" fill="currentColor"/><path d="M9 15v6m14-6v6M13 11h6" stroke="currentColor" strokeWidth="2"/></svg>
                        <span>{t("Yuanyu Studio")}<small>Infinite canvas</small></span>
                    </div>
                    <div className={styles.story}>
                        <h2 id="studio-intro-title">{t("One idea.")}<br/><span>{t("Infinite possibilities.")}</span></h2>
                        <p>{t("Bring images, video and inspiration together. Give every idea room to grow.")}</p>
                        <figure className={styles.canvas} aria-label={t("A creative canvas preview")}>
                            <svg className={styles.connections} viewBox="0 0 520 300" fill="none" aria-hidden="true"><path d="M174 146H208Q226 146 226 128V101Q226 83 244 83H277M226 128V237Q226 255 244 255H292"/><circle cx="174" cy="146" r="3.5"/><circle cx="277" cy="83" r="3.5"/><circle cx="292" cy="255" r="3.5"/></svg>
                            <div className={styles.promptNode}><span><Type size={14}/>{t("The starting point")}</span><p>{t("A quiet mountain, a new perspective.")}</p><div className={styles.nodeFooter}>{t("An idea takes shape")}<ArrowRight size={13}/></div></div>
                            <div className={styles.imageNode}><div className={styles.landscape}><svg viewBox="0 0 250 160" aria-hidden="true"><rect width="250" height="160" fill="var(--scene-sky)"/><circle cx="185" cy="39" r="17" fill="var(--scene-sun)"/><path d="M0 123L68 47L139 123L185 74L250 139V160H0Z" fill="var(--scene-back)"/><path d="M0 147L105 83L166 142L207 119L250 148V160H0Z" fill="var(--scene-front)"/><path d="M0 151Q75 132 140 151T250 147V160H0Z" fill="var(--scene-ground)"/></svg></div><span><Image size={13}/>{t("A new perspective")}</span></div>
                            <div className={styles.videoNode}><Video size={16}/><div><strong>{t("Let the story unfold")}</strong><span>{t("From still image to moving story")}</span></div><div className={styles.filmFrames} aria-hidden="true"><i/><i/><i/></div></div>
                        </figure>
                    </div>
                    <div className={styles.introFooter}><span>{t("Your canvas. Your key. Your pace.")}</span><ArrowRight size={16} aria-hidden="true"/></div>
                </section>
                <section className={styles.signIn} aria-labelledby="studio-sign-in-title">
                    <div className={styles.utilities}><Button variant="ghost" size="icon" aria-label={t("Toggle theme")} onClick={() => useThemeStore.getState().setTheme(theme === "dark" ? "light" : "dark")}>{theme === "dark" ? <Sun size={18}/> : <Moon size={18}/>}</Button></div>
                    <div className={styles.formContent}>
                        <header className={styles.heading}><span className={styles.welcome}>{t("Your creative workspace")}</span><h1 id="studio-sign-in-title">{verification ? t("Verify your identity") : titles[mode]}</h1><p>{verification ? t("Enter the code from your authenticator to continue.") : provider === "local" ? t("Use your Studio account") : t("Sign in with your Yuanyu API account")}</p></header>
                        <form className={styles.form} onSubmit={submit}>
                            {verification ? <div className={styles.field}><Label htmlFor="studio-code">{t("Authentication code")}</Label><Input id="studio-code" autoComplete="one-time-code" autoFocus required disabled={busy} value={code} onChange={(event) => setCode(event.target.value)} /></div> : <>
                                {emailField || provider === "yuanyu" ? <div className={styles.field}><Label htmlFor="studio-username">{t(provider === "local" ? mode === "login" ? "Email or username" : "Email address" : "Yuanyu username")}</Label><Input id="studio-username" type={provider === "local" && mode !== "login" ? "email" : "text"} autoComplete="username" required disabled={busy} value={username} onChange={(event) => setUsername(event.target.value)} /></div> : null}
                                {provider === "local" && (mode === "verify" || mode === "reset") ? <div className={styles.field}><Label htmlFor="studio-token">{t("Code from your email")}</Label><Input id="studio-token" autoComplete="one-time-code" required disabled={busy} value={token} onChange={(event) => setToken(event.target.value)} /></div> : null}
                                {passwordField ? <div className={styles.field}><div className={styles.passwordLabel}><Label htmlFor="studio-password">{t(mode === "reset" ? "New password" : "Password")}</Label>{mode === "login" ? provider === "local" ? <Button type="button" variant="link" disabled={busy} onClick={() => changeMode("forgot")}>{t("Forgot password")}</Button> : <a href="https://yuanyuapi.cyanyuu.com/reset" target="_blank" rel="noreferrer">{t("Forgot password")}</a> : null}</div><SettingsPasswordInput id="studio-password" label={t("Password")} autoComplete={mode === "register" || mode === "reset" ? "new-password" : "current-password"} minLength={provider === "local" && mode !== "login" ? 8 : undefined} maxLength={provider === "local" && mode !== "login" ? 128 : undefined} required disabled={busy} value={password} onChange={(event) => setPassword(event.target.value)} />{provider === "local" && mode !== "login" ? <p className={styles.help}>{t("Use 8–128 characters with letters, numbers, and symbols.")}</p> : null}</div> : null}
                            </>}
                            {error ? <p role="alert" className={styles.error}>{error}</p> : null}{notice ? <p role="status" className={styles.help}>{notice}</p> : null}
                            <Button type="submit" className={styles.submit} disabled={busy} aria-busy={busy}>{busy ? <><LoaderCircle size={17} className="animate-spin"/>{t("Loading…")}</> : <>{verification ? t("Verify and sign in") : mode === "login" ? t("Sign in to workspace") : titles[mode]}<ArrowRight size={17}/></>}</Button>
                            {!verification && provider === "local" && mode === "login" ? <p className={styles.productNote}>{t("Yuanyu API accounts can sign in to this project.")} <a href="https://yuanyuapi.cyanyuu.com/" target="_blank" rel="noopener noreferrer">{t("Learn about Yuanyu API")}</a></p> : null}
                            {verification ? <Button type="button" variant="ghost" disabled={busy} onClick={() => { setVerification(false); setCode(""); setError(""); }}>{t("Back to sign in")}</Button> : null}
                        </form>
                        {!verification && provider === "local" && mode === "login" ? <div className={styles.belowActions}>
                            <Button type="button" variant="link" disabled={busy} onClick={() => changeMode("register")}>{t("Create an account")}</Button>
                            <Button type="button" variant="outline" className={styles.providerSwitch} disabled={busy} onClick={() => { setProvider("yuanyu"); changeMode("login"); }}><PanelsTopLeft size={16}/>{t("Sign in with Yuanyu account")}</Button>
                        </div> : null}
                        {!verification && provider === "yuanyu" && mode === "login" ? <Button type="button" variant="ghost" className={styles.providerSwitchBack} disabled={busy} onClick={() => { setProvider("local"); changeMode("login"); }}><PanelsTopLeft size={16}/>{t("Back to Studio account sign-in")}</Button> : null}
                        {!verification && provider === "local" && mode !== "login" ? <p className={styles.registration}><Button type="button" variant="link" disabled={busy} onClick={() => changeMode("login")}>{t("Back to sign in")}</Button></p> : null}
                        <div className={styles.security}><ShieldCheck size={17}/><p>{t(provider === "local" ? "Studio passwords are stored as secure hashes. Verify your email before signing in." : "Your password is verified by Yuanyu API and is never stored in Studio.")}</p></div>
                    </div>
                    <footer className={styles.footer}><a href="https://github.com/basketikun/infinite-canvas" target="_blank" rel="noreferrer">{t("Built on basketikun / infinite-canvas")}</a><span>{t("Create at your own pace")}</span></footer>
                </section>
            </main>
        </div>
    </div>;
}
