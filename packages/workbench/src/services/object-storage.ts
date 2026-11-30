import { network } from "@workbench/services/network/runtime";
import { isPublicMediaUrl, uploadPublicMedia } from "@infinite-canvas/model-runtime/object-storage";
import { useWorkspaceConfigStore, workspaceConfigWrites } from "@workbench/stores/use-workspace-config-store";

export async function toPublicMediaUrl(source: string | Blob, signal?: AbortSignal, batchId?: string) {
    await workspaceConfigWrites.flush();
    if (typeof source === "string" && isPublicMediaUrl(source)) return source;
    const config = useWorkspaceConfigStore.getState().objectStorage;
    const readBlob = async (source: string | Blob) => {
        if (source instanceof Blob) return source;
        const response = await fetch(network.url(source), { signal });
        if (!response.ok) throw new Error("SCRIPT_REFERENCE_READ_FAILED");
        return response.blob();
    };
    // A partial or failing user configuration is never silently replaced by server hosting.
    const configured = Object.values(config).some((value) => typeof value === "string" && value.trim());
    if (!configured && batchId && network.temporaryMedia) {
        return network.temporaryMedia.upload(await readBlob(source), batchId, signal);
    }
    return uploadPublicMedia(source, config, readBlob, network.url, signal);
}
