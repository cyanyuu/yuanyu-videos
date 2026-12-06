import { useCallback, useRef, useState, type SetStateAction } from "react";
import { nanoid } from "nanoid";
import { toast } from "sonner";
import { uploadMediaFile, type UploadedFile, readMediaBlob } from "@workbench/services/file-storage";
import type { ReferenceVideo } from "@workbench/types/media";
import { workbenchMessageOptions } from "@workbench/components/ui/sonner";

export function useReferenceVideos() {
    const [videos, display] = useState<ReferenceVideo[]>([]);
    const current = useRef(videos);
    const setVideos = useCallback((update: SetStateAction<ReferenceVideo[]>) => {
        current.current = typeof update === "function" ? update(current.current) : update;
        display(current.current);
    }, []);
    const addVideoFiles = useCallback(async (files: File[], signal: AbortSignal) => {
        try {
            const added = await Promise.all(files.filter((file) => file.type.startsWith("video/")).map(async (file): Promise<ReferenceVideo> => {
                const saved: UploadedFile = await uploadMediaFile(file, "reference-video", signal);
                return { id: nanoid(), name: file.name, type: saved.mimeType, storageKey: saved.storageKey, bytes: saved.bytes, width: saved.width, height: saved.height, durationMs: saved.durationMs };
            }));
            if (added.length) setVideos((items) => [...items, ...added]);
            return added;
        } catch {
            if (!signal.aborted) toast.error("参考视频暂时无法添加，请检查文件后重试。", workbenchMessageOptions.error);
            return [];
        }
    }, [setVideos]);
    const readVideo = useCallback((item: ReferenceVideo, signal: AbortSignal) => readMediaBlob(item.storageKey, item.url, { signal }), []);
    return { videos, setVideos, addVideoFiles, readVideo };
}
