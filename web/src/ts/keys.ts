import { all, one, pageKey, post, target } from "./dom";
import { flashFrom } from "./flash";
import { refresh } from "./live";

/** Links and buttons say which key presses them: data-key="w". */
const keys = (): void =>
    document.addEventListener("keydown", (e) => {
        if (!pageKey(e)) return;
        if (e.key === "?") {
            const help = one<HTMLDialogElement>("#help");
            if (!help) return;
            e.preventDefault();
            help.showModal();
            return;
        }
        const hit = all<HTMLElement>("[data-key]").find((el) => el.dataset.key === e.key);
        if (!hit) return;
        e.preventDefault();
        hit.click();
    });

/** Ticks a todo from the calendar without leaving it. */
const ticks = (): void =>
    document.addEventListener("click", async (e) => {
        const tick = target(e)?.closest<HTMLElement>("[data-toggle]");
        if (!tick) return;
        e.preventDefault();
        e.stopPropagation();
        try {
            const res = await post(tick.dataset.toggle ?? "");
            flashFrom(res);
            if (res.ok) await refresh();
            else location.reload();
        } catch {
            location.reload();
        }
    });

export const startKeys = (): void => {
    keys();
    ticks();
    document.addEventListener("click", (e) => {
        if (target(e)?.closest("[data-help]")) one<HTMLDialogElement>("#help")?.showModal();
    });
};
