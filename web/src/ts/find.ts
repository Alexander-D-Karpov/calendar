import { all, one, target } from "./dom";

const MATCHES = ".ev, .point-item, .bar, .row-event, .routine-item, .month-item, .hit, .todo-row, .table tbody tr, .list-row";

/** Ctrl+F dims what does not match instead of the browser's find, which cannot see that. */
export const startFind = (): void => {
    let bar: HTMLElement | null = null;
    const page = (): HTMLElement | null => one("[data-findable]");

    const apply = (q: string): void => {
        const needle = q.trim().toLowerCase();
        const root = page();
        if (!root) return;
        all(MATCHES, root).forEach((el) => {
            const text = `${el.textContent} ${el.title}`.toLowerCase();
            el.classList.toggle("dim", needle !== "" && !text.includes(needle));
        });
    };

    const build = (): HTMLElement => {
        const el = document.createElement("div");
        el.className = "findbar";
        const input = document.createElement("input");
        input.type = "search";
        input.autocomplete = "off";
        input.placeholder = "Find on this page";
        input.setAttribute("aria-label", "Find on this page");
        input.addEventListener("input", () => apply(input.value));
        input.addEventListener("keydown", (e) => {
            if (e.key === "Escape") {
                e.preventDefault();
                input.value = "";
                apply("");
                el.hidden = true;
            } else if (e.key === "Enter") {
                e.preventDefault();
                const { from, to } = page()?.dataset ?? {};
                const q = input.value + (from && to ? ` after:${from} before:${to}` : "");
                location.assign("/search?" + new URLSearchParams({ q }));
            }
        });
        el.append(input);
        document.body.append(el);
        return el;
    };

    document.addEventListener("keydown", (e) => {
        if (!(e.ctrlKey || e.metaKey) || e.key.toLowerCase() !== "f" || e.shiftKey || e.defaultPrevented) return;
        if (one("dialog[open]") || !page() || target(e)?.closest("[data-native-find]")) return;
        e.preventDefault();
        bar ??= build();
        bar.hidden = false;
        const input = one<HTMLInputElement>("input", bar);
        input?.focus();
        input?.select();
    });
};
