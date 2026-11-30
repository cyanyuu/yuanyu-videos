import { useEffect, useState, type FormEvent } from "react";
import { Navigate } from "react-router-dom";
import { Button } from "@infinite-canvas/plugin-sdk/ui/button";
import { Input } from "@infinite-canvas/plugin-sdk/ui/input";
import { Label } from "@infinite-canvas/plugin-sdk/ui/label";
import { SettingsPasswordInput } from "@infinite-canvas/workbench/components/layout/settings-network-controls";
import { studioRequest, useStudioAccount } from "./cloud";
import { useTranslation } from "./i18n";

type ManagedUser = { id: number; identity: string; provider: "local" | "yuanyu"; verified: boolean; disabled: boolean; admin: boolean };
type UserAction = "enable" | "disable" | "revoke_sessions";

export default function StudioUsers() {
    const { t } = useTranslation();
    const account = useStudioAccount();
    const [users, setUsers] = useState<ManagedUser[]>([]);
    const [search, setSearch] = useState("");
    const [query, setQuery] = useState("");
    const [page, setPage] = useState(1);
    const [hasMore, setHasMore] = useState(false);
    const [refresh, setRefresh] = useState(0);
    const [loading, setLoading] = useState(true);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const [notice, setNotice] = useState("");
    const [selection, setSelection] = useState<{ user: ManagedUser; action: UserAction } | null>(null);
    const [password, setPassword] = useState("");
    const actions = { enable: t("Enable account"), disable: t("Disable account"), revoke_sessions: t("Revoke sessions") };

    useEffect(() => {
        if (!account.user?.admin) return;
        const controller = new AbortController();
        setLoading(true);
        setError("");
        void studioRequest(`admin/users?${new URLSearchParams({ page: String(page), email: query })}`, { signal: controller.signal })
            .then((response) => response.json())
            .then((data: { users: ManagedUser[]; hasMore: boolean }) => {
                if (!controller.signal.aborted) { setUsers(data.users); setHasMore(data.hasMore); }
            })
            .catch((failure) => { if (!controller.signal.aborted) setError(failure instanceof Error ? failure.message : "Request failed"); })
            .finally(() => { if (!controller.signal.aborted) setLoading(false); });
        return () => controller.abort();
    }, [account.user?.admin, page, query, refresh]);

    async function manage(event: FormEvent) {
        event.preventDefault();
        if (!selection || busy) return;
        setBusy(true);
        setError("");
        setNotice("");
        try {
            await studioRequest(`admin/users/${selection.user.id}`, { method: "POST", body: JSON.stringify({ action: selection.action, currentPassword: password }) });
            setSelection(null);
            setNotice(t("User updated"));
            setRefresh((value) => value + 1);
        } catch (failure) { setError(failure instanceof Error ? failure.message : "Request failed"); }
        finally { setPassword(""); setBusy(false); }
    }

    if (account.loading) return <main className="studio-page"><p role="status">{t("Loading…")}</p></main>;
    if (!account.user?.admin) return <Navigate to="/" replace />;
    return <main className="studio-page">
        <header className="studio-page-heading"><div><h1>{t("User management")}</h1><p>{t("Manage Studio access. Yuanyu account credentials remain managed by Yuanyu API.")}</p></div></header>
        <form className="studio-actions mb-6" onSubmit={(event) => { event.preventDefault(); setPage(1); setQuery(search.trim()); setRefresh((value) => value + 1); }}>
            <Label htmlFor="user-search">{t("Account identity")}</Label><Input id="user-search" className="max-w-xs" value={search} onChange={(event) => setSearch(event.target.value)} placeholder={t("Exact email or yuanyu:ID")} /><Button variant="outline" disabled={loading}>{t("Search")}</Button>
        </form>
        {error ? <p role="alert" className="studio-error mb-4">{t(error)}</p> : null}
        {notice ? <p role="status" className="studio-notice mb-4">{notice}</p> : null}
        {selection ? <form className="studio-settings-panel studio-form mb-6" onSubmit={manage}>
            <h2>{actions[selection.action]} · {selection.user.identity}</h2>
            <p className="studio-muted">{t("This invalidates the account's current sessions. Confirm with your administrator password.")}</p>
            <div className="studio-field max-w-sm"><Label htmlFor="admin-password">{t("Current administrator password")}</Label><SettingsPasswordInput id="admin-password" label={t("Password")} autoComplete="current-password" required disabled={busy} value={password} onChange={(event) => setPassword(event.target.value)} /></div>
            <div className="studio-actions"><Button disabled={busy}>{busy ? t("Loading…") : t("Confirm")}</Button><Button type="button" variant="ghost" disabled={busy} onClick={() => { setSelection(null); setPassword(""); }}>{t("Cancel")}</Button></div>
        </form> : null}
        {loading ? <p role="status">{t("Loading…")}</p> : <div className="studio-project-list">{users.map((user) => <div key={user.id} className="studio-project-row flex-wrap">
            <div className="studio-project-identity"><div><h3>{user.identity}</h3><p>{t(user.provider === "local" ? "Studio account" : "Yuanyu account")} · {t(user.disabled ? "Disabled" : !user.verified ? "Unverified" : "Enabled")}{user.admin ? ` · ${t("Administrator")}` : ""}</p></div></div>
            {!user.admin ? <div className="studio-row-actions flex-wrap">{([user.disabled ? "enable" : "disable", "revoke_sessions"] as UserAction[]).map((action) => <Button key={action} variant="ghost" size="sm" disabled={busy} onClick={() => { setSelection({ user, action }); setPassword(""); setError(""); setNotice(""); }}>{actions[action]}</Button>)}</div> : null}
        </div>)}</div>}
        {!loading && !users.length ? <p className="studio-muted">{t("No users found")}</p> : null}
        <div className="studio-actions mt-6"><Button variant="outline" disabled={loading || page === 1} onClick={() => setPage((value) => value - 1)}>{t("Previous page")}</Button><span>{page}</span><Button variant="outline" disabled={loading || !hasMore} onClick={() => setPage((value) => value + 1)}>{t("Next page")}</Button></div>
    </main>;
}
