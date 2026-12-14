import { useState } from "react";
import { NavLink, Outlet, useLocation, useMatch, Link } from "react-router-dom";
import { ArrowLeft, Cloud, FolderOpen, Globe, HardDrive, History, Image, Mail, Menu, Moon, Settings2, Sun, UserRound, UsersRound, X } from "lucide-react";
import { Button } from "@infinite-canvas/plugin-sdk/ui/button";
import { UserStatusActions } from "@infinite-canvas/workbench/components/layout/user-status-actions";
import { AppConfigModal } from "@infinite-canvas/workbench/components/layout/app-config-modal";
import { StorageNotice } from "@infinite-canvas/workbench/components/layout/storage-notice";
import { useThemeStore } from "@infinite-canvas/workbench/stores/use-theme-store";
import { CloudSyncRuntime, useStudioAccount, setProjectSync } from "./cloud";
import { useTranslation } from "./i18n";
import "./studio.css";
import { TemporaryMediaNotice } from "./temporary-media-notice";

export default function StudioShell() {
    const { t } = useTranslation();
    const canvas = useMatch("/canvas/:id");
    const location = useLocation();
    const account = useStudioAccount();
    const [menu, setMenu] = useState(false);
    const theme = useThemeStore((state) => state.theme);
    const inSystemSettings = location.pathname.startsWith("/admin/settings");
    const navigation = [["/", t("Workspace"), FolderOpen], ["/canvas", t("Local projects"), HardDrive], ["/cloud", t("Cloud projects"), Cloud], ["/create", t("Generate"), Image], ["/create/history", t("History"), History]] as const;
    const settingsNavigation = [["/admin/settings/mail", t("Email settings"), Mail], ["/admin/settings/model-api", t("Model API"), Globe], ["/admin/settings/temporary-media", t("Reference hosting"), Settings2]] as const;
    return <div className={`studio-shell ${canvas ? "studio-shell-canvas" : ""}`}>
        <CloudSyncRuntime />
        <TemporaryMediaNotice />
        {!canvas ? <>
            <aside className={`studio-sidebar ${menu ? "is-open" : ""}`}>
                <Link className="studio-brand" to="/" onClick={() => setMenu(false)}><svg viewBox="0 0 32 32" aria-hidden><path d="M5 7h8v8H5zM19 7h8v8h-8zM5 21h8v4H5zM19 21h8v4h-8z" fill="currentColor"/><path d="M9 15v6m14-6v6M13 11h6" stroke="currentColor" strokeWidth="2"/></svg><span>{t("Yuanyu Studio")}<small>Infinite canvas</small></span></Link>
                {inSystemSettings ? <>
                    <Button asChild variant="ghost" className="mb-3 justify-start gap-2 px-3"><Link to="/" onClick={() => setMenu(false)}><ArrowLeft size={18} aria-hidden /><span>{t("Back to workspace")}</span></Link></Button>
                    <div className="studio-nav-heading">{t("System settings")}</div>
                    <nav aria-label={t("System settings")}>{settingsNavigation.map(([to, label, Icon]) => <NavLink key={to} to={to} onClick={() => setMenu(false)}><Icon size={18} aria-hidden /><span>{label}</span></NavLink>)}</nav>
                </> : <>
                    <div className="studio-nav-heading">{t("Creative workspace")}</div>
                    <nav aria-label={t("Main navigation")}>{navigation.map(([to, label, Icon]) => <NavLink key={to} to={to} end={to === "/" || to === "/create"} onClick={() => setMenu(false)}><Icon size={18} aria-hidden /><span>{label}</span></NavLink>)}{account.user?.admin ? <><NavLink to="/admin/users" onClick={() => setMenu(false)}><UsersRound size={18} aria-hidden/><span>{t("User management")}</span></NavLink><NavLink to="/admin/settings" onClick={() => setMenu(false)}><Settings2 size={18} aria-hidden/><span>{t("System settings")}</span></NavLink></> : null}</nav>
                </>}
                <div className="studio-sidebar-bottom"><div className="studio-storage-caption"><Cloud size={16} aria-hidden/><span>{t("Cloud storage")}</span><span>{account.user ? `${Math.round(account.usedBytes / 1048576)} / ${Math.round((account.limits?.userBytes ?? 50 * 1048576) / 1048576)} MB` : t("Not signed in")}</span></div><progress aria-label={t("Cloud storage")} value={account.usedBytes} max={account.limits?.userBytes ?? 50 * 1048576}/><p>{t("Local creation. Cloud when you choose.")}</p><NavLink to="/account" onClick={() => setMenu(false)}><UserRound size={18} aria-hidden/><span>{account.user?.displayName || account.user?.username || t("Sign in")}</span></NavLink><a className="studio-attribution" href="https://github.com/basketikun/infinite-canvas" target="_blank" rel="noreferrer">{t("Built on basketikun / infinite-canvas")}</a></div>
            </aside>
            <div className="studio-topbar"><Button variant="ghost" size="icon" className="studio-menu" aria-label={menu ? t("Close navigation") : t("Open navigation")} onClick={() => setMenu(!menu)}>{menu ? <X size={18}/> : <Menu size={18}/>}</Button><span>{t("Your next idea starts here.")}</span><div className="studio-topbar-actions"><Button variant="ghost" size="icon" aria-label={t("Toggle theme")} onClick={() => useThemeStore.getState().setTheme(theme === "dark" ? "light" : "dark")}>{theme === "dark" ? <Sun size={17}/> : <Moon size={17}/>}</Button><UserStatusActions/><Button asChild variant="outline"><Link to="/account">{account.user ? t("Account") : t("Sign in")}</Link></Button></div></div>
        </> : null}
        <div className="studio-sheet"><Outlet/></div>
        {canvas?.params.id ? <div className="studio-sync-bar"><Cloud size={14} aria-hidden/><span>{account.syncing.includes(canvas.params.id) ? t("Syncing…") : account.errors[canvas.params.id] ? t("Sync paused") : account.links[canvas.params.id]?.enabled ? t("Automatic sync on") : t("Saved on this device")}</span><Button asChild variant="ghost" size="sm"><Link to="/cloud">{t("Cloud projects")}</Link></Button>{account.links[canvas.params.id]?.enabled ? <Button variant="ghost" size="sm" onClick={() => void setProjectSync(canvas.params.id!, false)}>{t("Pause sync")}</Button> : null}</div> : null}
        <StorageNotice>{(noticeOpen) => <AppConfigModal noticeOpen={noticeOpen} hideModelConfiguration/>}</StorageNotice>
    </div>;
}
