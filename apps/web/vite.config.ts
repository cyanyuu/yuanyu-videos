import { workbenchViteConfig } from "../../packages/workbench/vite";

const config = workbenchViteConfig(new URL("./", import.meta.url));
export default { ...config, server: { ...config.server, proxy: { "/api": "http://127.0.0.1:8080" } } };
