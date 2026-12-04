async function startStudio() {
    const setup = await fetch("/api/setup/status", { cache: "no-store" });
    if (!setup.ok) throw new Error("Setup status unavailable");
    const { initialized } = await setup.json() as { initialized: boolean };
    if (!initialized) {
        const { showInitialSetup } = await import("./studio/sign-in");
        showInitialSetup();
        return;
    }
    const response = await fetch("/api/auth/me", { credentials: "same-origin", cache: "no-store" });
    if (response.status === 401) {
        const { showSignIn } = await import("./studio/sign-in");
        showSignIn();
        return;
    }
    if (!response.ok) throw new Error("Account unavailable");
    const { user } = await response.json() as { user: { id: number } };
    const { configureBrowserUserScope } = await import("@infinite-canvas/workbench/utils/indexed-db");
    configureBrowserUserScope(user.id);
    const { startBrowser } = await import("@infinite-canvas/workbench/startup/browser");
    const { createTemporaryMedia } = await import("./studio/temporary-media");
    await startBrowser({
        sessionChannels: true,
        temporaryMedia: createTemporaryMedia(user.id),
        mapUrl: (source) => {
            if (URL.canParse(source) && new URL(source).hostname === "ark-acg-cn-beijing.tos-cn-beijing.volces.com") {
                return `/api/network?url=${encodeURIComponent(source)}`;
            }
            if (!source.startsWith("https://yuanyuapi.cyanyuu.com/")) return source;
            const url = new URL(source);
            return `/api/relay/${user.id}${url.pathname}${url.search}`;
        },
    });
    const { useTemporaryMediaStore } = await import("@infinite-canvas/workbench/stores/use-temporary-media-store");
    void useTemporaryMediaStore.getState().load();
    const { callScriptsReady, updateCallScripts } = await import("@infinite-canvas/workbench/stores/use-call-script-store");
    await callScriptsReady;
    const required = new Set(["openai-chat-text", "openai-image", "openai-video", "openai-audio"]);
    await updateCallScripts((state) => ({
        scripts: state.scripts,
        removedBuiltinIds: state.removedBuiltinIds.filter((id) => !required.has(id)),
    }));
    const { useConfigStore, selectableModelsByCapability } = await import("@infinite-canvas/workbench/stores/use-config-store");
    const { config, updateConfig } = useConfigStore.getState();
    for (const [capability, field] of [["image", "imageModel"], ["video", "videoModel"], ["text", "textModel"], ["audio", "audioModel"]] as const) {
        const available = selectableModelsByCapability(config, capability);
        if (!available.includes(config[field])) updateConfig(field, available[0] ?? "");
    }
    return import("./bootstrap");
}

void startStudio().catch((error) => {
    console.error("[web] startup failed", error);
    const root = document.getElementById("root")!;
    root.textContent = "暂时无法打开画布。请确认浏览器允许保存网站数据，然后重试。";
    const button = document.createElement("button");
    button.textContent = "重试";
    button.onclick = () => location.reload();
    root.append(button);
});
