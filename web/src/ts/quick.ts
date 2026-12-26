import { all, enhance, fragment, one, pageKey } from "./dom";

const DELAY = 150;

/**
 * What the typed text will be understood as. The server parses it again, so
 * this can never disagree with what is stored, only stay silent.
 */
const hints: [RegExp, (m: RegExpMatchArray) => string][] = [
    [/\b(today|tonight|tomorrow|tmr|yesterday)\b/i, (m) => m[1].toLowerCase()],
    [/\bin\s+\d{1,3}\s*(?:d|days?|w|weeks?)\b/i, (m) => m[0].toLowerCase()],
    [/\b(?:next\s+|this\s+)?(?:mon|tue|wed|thu|fri|sat|sun)[a-z]*\b/i, (m) => m[0].toLowerCase()],
    [/\b\d{4}-\d{2}-\d{2}\b/, (m) => m[0]],
    [/\b(?:at\s+)?([01]?\d|2[0-3])[:.][0-5]\d\s*(?:am|pm)?\b/i, (m) => m[0].trim()],
    [/\bfor\s+\d{1,3}\s*(?:m|min|mins|minutes|h|hr|hrs|hours)\b/i, (m) => m[0].toLowerCase()],
    [/(?:^|\s)#[\p{L}\p{N}_-]+/u, (m) => m[0].trim()],
    [/(?:^|\s)(!{1,3})(?:\s|$)/, (m) => "priority " + m[1].length],
];

const understood = (text: string): string =>
    hints
        .flatMap(([re, label]) => {
            const m = text.match(re);
            return m ? [label(m)] : [];
        })
        .join(", ");

const setup = (form: HTMLFormElement): void => {
    const input = one<HTMLInputElement>("input[name=title]", form);
    const hint = one("[data-quick-hint]", form);
    const pop = one("[data-quick-pop]", form);
    const found = one("[data-quick-found]", form);
    if (!input) return;
    let timer = 0;
    let turn = 0;
    const find = async (q: string): Promise<void> => {
        const mine = ++turn;
        const res = q ? await fragment("/search?" + new URLSearchParams({ q })).catch(() => null) : null;
        if (mine === turn && found) found.innerHTML = res?.ok ? await res.text() : "";
    };
    const sync = (): void => {
        const text = input.value.trim();
        const seen = understood(text);
        if (hint) {
            hint.textContent = seen;
            hint.hidden = !seen;
        }
        if (!pop) return;
        pop.hidden = !text;
        window.clearTimeout(timer);
        timer = window.setTimeout(() => void find(text), DELAY);
    };
    input.addEventListener("input", sync);
    input.addEventListener("focus", () => pop && input.value.trim() && (pop.hidden = false));
    form.addEventListener("focusout", (e) => {
        if (pop && !form.contains(e.relatedTarget as Node | null)) pop.hidden = true;
    });
    form.addEventListener("keydown", (e) => {
        if (!pop || pop.hidden) return;
        if (e.key === "Escape") {
            pop.hidden = true;
            input.focus();
            return;
        }
        if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
        const stops = [input, ...all("a, button", pop)];
        const at = stops.indexOf(document.activeElement as HTMLElement);
        e.preventDefault();
        stops[(at + (e.key === "ArrowDown" ? 1 : -1) + stops.length) % stops.length].focus();
    });
    sync();
};

export const startQuick = (): void => {
    enhance((root) => all<HTMLFormElement>("form[data-quick]", root).forEach(setup));
    document.addEventListener("keydown", (e) => {
        const box = e.key === "/" && pageKey(e) ? one<HTMLInputElement>("[data-search]") : null;
        if (!box) return;
        e.preventDefault();
        box.focus();
    });
};
