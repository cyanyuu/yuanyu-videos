import type { NetworkAdapter } from "@infinite-canvas/workbench/services/network/runtime";
import { useTemporaryMediaStore } from "@infinite-canvas/workbench/stores/use-temporary-media-store";
import { ModelExecutionError } from "@infinite-canvas/shared/model-http";
import i18n from "i18next";

export function createTemporaryMedia(userId: number): NonNullable<NetworkAdapter["temporaryMedia"]> {
    const headers = { "X-Requested-With": "YuanyuStudio", "X-Studio-User": String(userId) };
    return {
        async upload(blob, batchId, signal) {
            const response = await fetch(`/api/temporary-media/${batchId}`, { method: "POST", headers, body: blob, signal });
            if (!response.ok) {
                const data = await response.json().catch(() => ({})) as { error?: string };
                throw new ModelExecutionError("SCRIPT_STORAGE_UPLOAD_FAILED", data.error ? i18n.t(data.error) : undefined);
            }
            const data = await response.json() as { url: string };
            if (!data.url || !data.url.startsWith("https://")) throw new ModelExecutionError("SCRIPT_STORAGE_UPLOAD_FAILED");
            useTemporaryMediaStore.getState().reveal();
            return data.url;
        },
        async readNotice() {
            const response = await fetch("/api/account/temporary-media-notice", { headers, cache: "no-store" });
            if (!response.ok) throw new Error("Preference unavailable");
            return response.json() as Promise<{ show: boolean }>;
        },
        async saveNotice(show) {
            const response = await fetch("/api/account/temporary-media-notice", { method: "PUT", headers: { ...headers, "Content-Type": "application/json" }, body: JSON.stringify({ show }) });
            if (!response.ok) throw new Error("Preference could not be saved");
        },
    };
}
