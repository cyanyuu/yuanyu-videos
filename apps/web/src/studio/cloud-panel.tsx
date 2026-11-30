import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Button } from "@infinite-canvas/plugin-sdk/ui/button";
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from "@infinite-canvas/plugin-sdk/ui/alert-dialog";
import { Cloud, CloudDownload, CloudUpload, HardDrive, LoaderCircle, Pause, Play, RefreshCw, Trash2 } from "lucide-react";
import { useCanvasStore } from "@infinite-canvas/workbench/stores/canvas/use-canvas-store";
import { deleteCloudProject, openCloudProject, refreshCloudProjects, setProjectSync, useStudioAccount, type CloudProject } from "./cloud";
import { useTranslation } from "./i18n";
import "./cloud-panel.css";

export function formatCloudBytes(bytes: number) {
    if (bytes < 1024 * 1024) return `${Math.ceil(bytes / 1024)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export default function CloudPanel() {
    const { t } = useTranslation();
    const account = useStudioAccount();
    const projects = useCanvasStore((store) => store.projects);
    const hydrated = useCanvasStore((store) => store.hydrated);
    const navigate = useNavigate();
    const [busy, setBusy] = useState("");
    const [error, setError] = useState("");
    const [deleting, setDeleting] = useState<CloudProject | null>(null);

    async function action(id: string, run: () => Promise<unknown>) {
        setBusy(id); setError("");
        try { await run(); } catch (failure) { setError(failure instanceof Error ? t(failure.message) : t("Request failed")); }
        finally { setBusy(""); }
    }

    return <main className="studio-page studio-cloud">
        <header className="studio-page-heading"><div><h1>{t("Cloud projects")}</h1><p>{t("Keep your favorites within reach. Everything else stays on your device.")}</p></div><Button variant="outline" disabled={!!busy || !account.user} onClick={() => void action("refresh", refreshCloudProjects)}><RefreshCw aria-hidden className={`size-4 ${busy === "refresh" ? "animate-spin" : ""}`} />{t("Refresh")}</Button></header>
        {account.loading ? <p role="status">{t("Loading account…")}</p> : !account.user ? <section className="studio-empty"><Cloud aria-hidden className="size-8" /><h2>{t("A home for selected projects")}</h2><p>{t("Sign in to save up to 5 projects and 50 MB in the cloud. Local projects remain available without an account.")}</p><Button asChild><Link to="/account">{t("Sign in")}</Link></Button></section> : <>
            <section className="studio-cloud-usage" aria-label={t("Cloud storage usage")}>
                <div><p className="studio-muted">{t("Cloud storage")}</p><p className="studio-usage-number">{formatCloudBytes(account.usedBytes)}<span> / {formatCloudBytes(account.limits?.userBytes ?? 50 * 1024 * 1024)}</span></p><progress aria-label={t("Cloud storage usage")} value={account.usedBytes} max={account.limits?.userBytes ?? 50 * 1024 * 1024} /></div>
                <div><p className="studio-muted">{t("Saved projects")}</p><p className="studio-usage-number">{account.projects.length}<span> / {account.limits?.projects ?? 5}</span></p><p className="studio-field-help">{t("Delete a cloud copy to free its space. Your local draft is kept.")}</p></div>
            </section>
            {error || account.error ? <p role="alert" className="studio-error">{error || t(account.error)}</p> : null}
            <section className="studio-cloud-section"><div className="studio-section-heading"><h2>{t("In the cloud")}</h2><p>{t("Open a project on this device, then enable sync when you are ready to edit.")}</p></div>
                {account.projects.length ? <div className="studio-project-list">{account.projects.map((project) => {
                    const link = Object.entries(account.links).filter(([id, value]) => value.remoteId === project.id && projects.some((local) => local.id === id)).sort((a, b) => b[1].revision - a[1].revision)[0];
                    const syncError = link ? account.errors[link[0]] : "";
                    const syncing = link && account.syncing.includes(link[0]);
                    return <article key={project.id} className="studio-project-row">
                        <div className="studio-project-identity"><Cloud aria-hidden className="size-5" /><div><h3>{project.name}</h3><p>{formatCloudBytes(project.size)} · {syncing ? t("Syncing…") : syncError ? t("Sync paused") : link?.[1].enabled ? t("Automatic sync on") : t("Cloud copy saved")}</p>{syncError ? <p role="alert" className="studio-error">{t(syncError)}</p> : null}</div></div>
                        <div className="studio-row-actions"><Button variant="outline" size="sm" disabled={!!busy || !!syncing} onClick={() => void action(project.id, async () => { navigate(`/canvas/${await openCloudProject(project)}`); })}>{busy === project.id ? <LoaderCircle aria-hidden className="size-4 animate-spin" /> : null}{t("Open")}</Button>
                            {link ? <Button variant="ghost" size="sm" disabled={!!busy || !!syncing} onClick={() => void action(`sync:${project.id}`, () => setProjectSync(link[0], !link[1].enabled))}>{link[1].enabled ? <Pause aria-hidden className="size-4" /> : <Play aria-hidden className="size-4" />}{link[1].enabled ? t("Pause sync") : t("Enable sync")}</Button> : null}
                            <Button variant="ghost" size="icon-sm" aria-label={t("Download a fresh cloud copy")} title={t("Download a fresh cloud copy")} disabled={!!busy || !!syncing} onClick={() => void action(`download:${project.id}`, async () => { navigate(`/canvas/${await openCloudProject(project, true)}`); })}><CloudDownload aria-hidden className="size-4" /></Button>
                            <Button variant="ghost" size="icon-sm" aria-label={t("Delete cloud copy")} disabled={!!busy || !!syncing} onClick={() => setDeleting(project)}><Trash2 aria-hidden className="size-4" /></Button></div>
                    </article>;
                })}</div> : <div className="studio-inline-empty"><p>{t("No cloud projects yet. Choose a local project below to upload your first copy.")}</p></div>}
            </section>
            <section className="studio-cloud-section"><div className="studio-section-heading"><h2>{t("On this device")}</h2><p>{t("Only projects you explicitly select are uploaded. API keys and channel settings are excluded.")}</p></div>
                {!hydrated ? <p role="status">{t("Loading projects…")}</p> : projects.length ? <div className="studio-project-list">{projects.map((project) => {
                    const link = account.links[project.id];
                    const syncing = account.syncing.includes(project.id);
                    const syncError = account.errors[project.id];
                    return <article className="studio-project-row" key={project.id}><div className="studio-project-identity"><HardDrive aria-hidden className="size-5" /><div><h3>{project.title}</h3><p>{syncing ? t("Syncing…") : syncError ? t("Sync paused") : link?.enabled ? t("Automatic sync on") : t("Saved on this device")}</p>{syncError ? <p role="alert" className="studio-error">{t(syncError)}</p> : null}</div></div><div className="studio-row-actions"><Button variant="ghost" size="sm" asChild><Link to={`/canvas/${project.id}`}>{t("Open")}</Link></Button><Button variant="outline" size="sm" disabled={!!busy || syncing || !link && account.projects.length >= (account.limits?.projects ?? 5)} onClick={() => void action(project.id, () => setProjectSync(project.id, !link?.enabled))}>{syncing ? <LoaderCircle aria-hidden className="size-4 animate-spin" /> : link?.enabled ? <Pause aria-hidden className="size-4" /> : <CloudUpload aria-hidden className="size-4" />}{link?.enabled ? t("Pause sync") : t("Save to cloud")}</Button></div></article>;
                })}</div> : <div className="studio-inline-empty"><p>{t("Create a canvas first. Local projects do not count toward your cloud limit.")}</p><Button variant="outline" asChild><Link to="/canvas?mode=new">{t("Create a canvas")}</Link></Button></div>}
            </section>
        </>}
        <AlertDialog open={!!deleting} onOpenChange={(open) => { if (!open && busy !== "delete") setDeleting(null); }}><AlertDialogContent><AlertDialogHeader><AlertDialogTitle>{t("Delete cloud copy?")}</AlertDialogTitle><AlertDialogDescription>{t("This removes the project and its uploaded media from the cloud. Local copies on your devices are kept. This cannot be undone.")}</AlertDialogDescription></AlertDialogHeader><AlertDialogFooter><AlertDialogCancel disabled={busy === "delete"}>{t("Cancel")}</AlertDialogCancel><AlertDialogAction variant="destructive" disabled={busy === "delete"} onClick={(event) => {
            event.preventDefault();
            if (!deleting) return;
            void action("delete", async () => { await deleteCloudProject(deleting); setDeleting(null); });
        }}>{busy === "delete" ? <LoaderCircle aria-hidden className="size-4 animate-spin" /> : null}{t("Delete cloud copy")}</AlertDialogAction></AlertDialogFooter></AlertDialogContent></AlertDialog>
    </main>;
}
