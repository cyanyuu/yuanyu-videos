import { NavLink, Navigate, Outlet } from "react-router-dom";
import { Mail, Settings2 } from "lucide-react";
import { useStudioAccount } from "./cloud";
import { useTranslation } from "./i18n";

export default function SystemSettings() {
    const { t } = useTranslation();
    const account = useStudioAccount();
    if (account.loading) return <div className="studio-page" role="status">{t("Loading…")}</div>;
    if (!account.user?.admin) return <Navigate to="/" replace />;
    const tabs = [["mail", "Email settings", Mail], ["temporary-media", "Reference hosting", Settings2]] as const;
    return <section className="flex h-full min-h-0 flex-col">
        <header className="shrink-0 border-b border-border px-6 pt-6">
            <h1 className="mb-5 text-xl font-semibold">{t("System settings")}</h1>
            <nav aria-label={t("System settings")} className="flex flex-wrap gap-2 pb-3">
                {tabs.map(([path, label, Icon]) => <NavLink key={path} to={path} className={({ isActive }) => `flex items-center gap-2 rounded-md px-3 py-2 text-sm focus-visible:outline-2 focus-visible:outline-ring ${isActive ? "bg-accent font-medium text-foreground" : "text-muted-foreground hover:bg-accent"}`}><Icon className="size-4" aria-hidden />{t(label)}</NavLink>)}
            </nav>
        </header>
        <div className="min-h-0 flex-1 overflow-auto"><Outlet /></div>
    </section>;
}
