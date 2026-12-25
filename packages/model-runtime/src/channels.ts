import axios from "axios";
import type { ListedChannelModel, ModelListFormat } from "@infinite-canvas/shared/channels";
import { ModelExecutionError } from "@infinite-canvas/shared/model-http";
import { buildModelApiUrl } from "./script.js";

export async function fetchChannelModels(baseUrl: string, apiKey: string, format: ModelListFormat, mapUrl: (url: string) => string, signal?: AbortSignal): Promise<ListedChannelModel[]> {
    const base = baseUrl.replace(/\/+$/, "");
    const root = /\/v1(?:beta)?$/i.test(base) ? base : `${base}/v1beta`;
    const endpoint = format === "gemini" ? `${root}/models` : buildModelApiUrl(baseUrl, "/models");
    const url = mapUrl(endpoint);
    try {
        const response = await axios.get(url, {
            headers: format === "gemini" ? { "x-goog-api-key": apiKey, "Content-Type": "application/json" } : { Authorization: `Bearer ${apiKey}` },
            signal,
        });
        if (response.data.error) throw new axios.AxiosError("Model list failed", undefined, response.config, response.request, response);
        const list = format === "gemini" ? response.data.models : response.data.data ?? response.data.models;
        const models = new Map<string, ListedChannelModel>();
        for (const item of list ?? []) {
            const id = typeof item === "string" ? item : item?.id ?? item?.name ?? item?.model;
            const name = typeof id === "string" ? id.replace(/^models\//, "") : "";
            if (!name) continue;
            const endpoints: unknown = item?.supported_endpoint_types;
            const supportedEndpointTypes = Array.isArray(endpoints) ? endpoints.filter((value): value is string => typeof value === "string") : [];
            const existing = models.get(name);
            models.set(name, {
                name,
                supportedEndpointTypes: existing
                    ? [...new Set([...existing.supportedEndpointTypes, ...supportedEndpointTypes])]
                    : supportedEndpointTypes,
            });
        }
        return [...models.values()].sort((a, b) => a.name.localeCompare(b.name));
    } catch (error) {
        signal?.throwIfAborted();
        if (axios.isCancel(error)) throw error;
        if (axios.isAxiosError(error)) {
            const status = error.response?.status;
            console.warn("[channels] model list request failed", { status, code: error.code });
            if (error.response?.data?.error?.code === "UPSTREAM_KEY_REJECTED") throw new ModelExecutionError("MODEL_LIST_AUTH", "Yuanyu API rejected this model API key. Copy a complete model API key from Yuanyu API token management; login passwords and personal access tokens cannot be used here.");
            if (status === 401 || status === 403 || error.response?.data?.error?.code === "invalid_api_key") throw new ModelExecutionError("MODEL_LIST_AUTH");
            if (status === 429) throw new ModelExecutionError("MODEL_LIST_LIMITED");
            if (!error.response) throw new ModelExecutionError(url !== endpoint ? "MODEL_PROXY" : "MODEL_LIST_CONNECTION");
        }
        throw new ModelExecutionError("MODEL_LIST_FAILED");
    }
}
