import { Navigate, Outlet } from "react-router-dom";
import { useStudioAccount } from "./cloud";
import { useTranslation } from "./i18n";

export default function SystemSettings() {
    const { t } = useTranslation();
    const account = useStudioAccount();
    if (account.loading) return <div className="studio-page" role="status">{t("Loading…")}</div>;
    if (!account.user?.admin) return <Navigate to="/" replace />;
    return <section className="flex h-full min-h-0 flex-col">
        <header className="shrink-0 border-b border-border px-6 pt-6">
            <h1 className="mb-5 text-xl font-semibold">{t("System settings")}</h1>
        </header>
        <div className="min-h-0 flex-1 overflow-auto"><Outlet /></div>
    </section>;
}
