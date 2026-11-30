import { X } from "lucide-react";
import { Button } from "@infinite-canvas/plugin-sdk/ui/button";
import { useTemporaryMediaStore } from "@infinite-canvas/workbench/stores/use-temporary-media-store";
import { useConfigStore } from "@infinite-canvas/workbench/stores/use-config-store";
import { useThemeStore } from "@infinite-canvas/workbench/stores/use-theme-store";
import { canvasThemes } from "@infinite-canvas/workbench/lib/canvas-theme";
import { useTranslation } from "./i18n";

export function TemporaryMediaNotice() {
    const { t } = useTranslation();
    const notice = useTemporaryMediaStore();
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    if (!notice.visible || !notice.show || notice.loading) return null;
    return <aside aria-label={t("Temporary reference hosting")} aria-live="polite" className="fixed right-4 top-24 z-40 w-72 max-w-[calc(100vw-2rem)] rounded-lg border p-4 text-sm" style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text }}>
        <div className="flex items-start justify-between gap-3"><h2 className="text-sm font-medium">{t("Temporary reference hosting")}</h2><Button type="button" variant="ghost" size="icon-xs" aria-label={t("Close notice")} onClick={notice.close}><X aria-hidden className="size-3.5" /></Button></div>
        <p className="mt-2 text-xs leading-5" style={{ color: theme.node.muted }}>{t("The server temporarily hosts these references for the model. They are removed when the task ends or the hosting period expires.")}</p>
        <p className="mt-2 text-xs leading-5" style={{ color: theme.node.muted }}>{t("Use references often? You can configure your own object storage.")}</p>
        <div className="mt-3 flex items-center justify-between gap-2"><Button type="button" variant="ghost" size="xs" onClick={() => useConfigStore.getState().openConfigDialog(false, "builtin:object-storage")}>{t("Configure storage")}</Button><label className="flex cursor-pointer items-center gap-2 text-xs"><input type="checkbox" className="workbench-checkbox size-3.5" checked={!notice.show} disabled={notice.saving} onChange={(event) => void notice.setShow(!event.target.checked)} />{t("Do not show again")}</label></div>
        {notice.error ? <p role="status" className="mt-2 text-xs">{t(notice.error)}</p> : null}
    </aside>;
}
