import { PluginPageView } from "@infinite-canvas/workbench/components/plugins/plugin-contributions";
import { createBrowserRouter, Navigate } from "react-router-dom";

import StudioShell from "./studio/shell";
import StudioHome from "./studio/home";
import StudioAccount from "./studio/account";
import StudioCloud from "./studio/cloud-panel";
import StudioUsers from "./studio/users";
import TemporaryMediaSettings from "./studio/temporary-media-settings";
import AssetsPage from "@infinite-canvas/workbench/pages/assets";
import CanvasPage from "@infinite-canvas/workbench/pages/canvas";
import CanvasProjectPage from "@infinite-canvas/workbench/pages/canvas/project";
import CreatePage from "@infinite-canvas/workbench/pages/create";
import CreateHistoryPage from "@infinite-canvas/workbench/pages/create/history";
import NotFound from "@infinite-canvas/workbench/pages/not-found";
import PromptsPage from "@infinite-canvas/workbench/pages/prompts";

export const router = createBrowserRouter([
    {
        element: <StudioShell />,
        children: [
            { path: "/extensions/:pageId", element: <PluginPageView /> },
            { path: "/", element: <StudioHome /> },
            { path: "/connection", element: <Navigate to="/" replace /> },
            { path: "/account", element: <StudioAccount /> },
            { path: "/admin/users", element: <StudioUsers /> },
            { path: "/admin/temporary-media", element: <TemporaryMediaSettings /> },
            { path: "/cloud", element: <StudioCloud /> },
            { path: "/create/history", element: <CreateHistoryPage /> },
            { path: "/create", element: <CreatePage /> },
            { path: "/assets", element: <AssetsPage /> },
            { path: "/prompts", element: <PromptsPage /> },
            { path: "/canvas", element: <CanvasPage /> },
            { path: "/canvas/:id", element: <CanvasProjectPage /> },
            { path: "*", element: <NotFound /> },
        ],
    },
]);
