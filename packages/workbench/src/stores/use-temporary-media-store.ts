import { create } from "zustand";
import { network } from "@workbench/services/network/runtime";

type TemporaryMediaStore = {
    show: boolean;
    visible: boolean;
    dismissed: boolean;
    loading: boolean;
    saving: boolean;
    error: string;
    load: () => Promise<void>;
    reveal: () => void;
    close: () => void;
    setShow: (show: boolean) => Promise<void>;
};

export const useTemporaryMediaStore = create<TemporaryMediaStore>((set, get) => ({
    show: true, visible: false, dismissed: false, loading: true, saving: false, error: "",
    async load() {
        if (!network.temporaryMedia) return;
        try {
            const preference = await network.temporaryMedia.readNotice();
            set({ show: preference.show, loading: false });
        } catch {
            set({ loading: false, error: "Preference unavailable" });
        }
    },
    reveal() {
        if (get().show && !get().dismissed) set({ visible: true });
    },
    close() { set({ visible: false, dismissed: true }); },
    async setShow(show) {
        if (!network.temporaryMedia || get().saving) return;
        set({ saving: true, error: "" });
        try {
            await network.temporaryMedia.saveNotice(show);
            set({ show, visible: false, dismissed: !show });
        } catch {
            set({ error: "Preference could not be saved" });
        } finally { set({ saving: false }); }
    },
}));
