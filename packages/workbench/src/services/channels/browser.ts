import { appDatabase, browserUserScope } from "@workbench/utils/indexed-db";
import { network } from "@workbench/services/network/runtime";
import localforage from "localforage";
import { fetchChannelModels } from "@infinite-canvas/model-runtime/channels";

import type { ChannelAdapter } from "./runtime";
import type { ModelChannel } from "@infinite-canvas/shared/channels";

async function saveEncryptedAccountChannels(channels: ModelChannel[]) {
    const response = await fetch("/api/account/api-keys", {
        method: "PUT",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json", "X-Requested-With": "YuanyuStudio" },
        body: JSON.stringify({ channels }),
    });
    if (!response.ok) throw new Error("Could not save encrypted account API keys.");
}

export function createBrowserChannels(sessionOnly = false): ChannelAdapter {
    const store = localforage.createInstance({ name: appDatabase, storeName: "channels", driver: localforage.INDEXEDDB });
    return {
        load: async () => {
            if (!sessionOnly) return store.getItem<ModelChannel[]>("channels");
            const response = await fetch("/api/account/api-keys", { credentials: "same-origin", cache: "no-store", headers: { "X-Requested-With": "YuanyuStudio" } });
            if (!response.ok) throw new Error("Could not load encrypted account API keys.");
            const saved = (await response.json() as { channels: ModelChannel[] | null }).channels;
            const legacyKey = `yuanyu:channels:${browserUserScope}`;
            if (saved) {
                sessionStorage.removeItem(legacyKey);
                return saved;
            }
            const legacy = sessionStorage.getItem(legacyKey);
            if (!legacy) return null;
            const channels = JSON.parse(legacy) as ModelChannel[];
            await saveEncryptedAccountChannels(channels);
            sessionStorage.removeItem(legacyKey);
            return channels;
        },
        async save(channels) {
            if (sessionOnly) {
                await saveEncryptedAccountChannels(channels);
            } else await store.setItem("channels", channels);
            return channels;
        },
        listModels: (channel, group, format, signal) => fetchChannelModels(channel.baseUrl, group.apiKey, format, network.url, signal),
    };
}
