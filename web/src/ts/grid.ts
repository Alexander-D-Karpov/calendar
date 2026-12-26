import { all, one } from "./dom";

export const SLOTS = 288;
export const SLOT_MINUTES = 5;

export const gridOf = (root: ParentNode): HTMLElement | null => one(".grid", root);
const scrollerOf = (grid: HTMLElement): HTMLElement => one(".grid-scroll", grid) ?? grid;

export interface Scroll {
    top: number;
    left: number;
}

export const keepScroll = (region: HTMLElement): Scroll | undefined => {
    const grid = gridOf(region);
    if (!grid) return undefined;
    const s = scrollerOf(grid);
    return { top: s.scrollTop, left: s.scrollLeft };
};

/** Puts the current time in view, with today at the left and only the tail of yesterday beside it. */
export const placeGrid = (grid: HTMLElement, at?: Scroll): void => {
    const s = scrollerOf(grid);
    if (at) {
        s.scrollTop = at.top;
        s.scrollLeft = at.left;
        return;
    }
    const now = one(".now", grid);
    if (now) s.scrollTop = Math.max(0, now.offsetTop - s.clientHeight / 3);
    const today = one(".grid-col.today", grid);
    if (today && s.scrollWidth > s.clientWidth) {
        const gutter = one(".grid-hours", grid)?.offsetWidth ?? 0;
        s.scrollLeft = Math.max(0, today.offsetLeft - gutter - (s.clientWidth - gutter) * 0.08);
    }
};

export const classNum = (el: Element, prefix: string): number => {
    for (const c of el.classList) if (c.startsWith(prefix)) return Number(c.slice(prefix.length)) || 0;
    return 0;
};

export const setClass = (el: Element, prefix: string, n: number): void => {
    for (const c of [...el.classList]) if (c.startsWith(prefix)) el.classList.remove(c);
    el.classList.add(prefix + n);
};

/** The hours are printed in the format of the account, so they tell which one to mirror. */
export const clock = (grid: HTMLElement, minutes: number): string => {
    const m = ((minutes % 1440) + 1440) % 1440;
    const [h, mm] = [Math.floor(m / 60), String(m % 60).padStart(2, "0")];
    if (grid.dataset.clock !== "12") return `${String(h).padStart(2, "0")}:${mm}`;
    return `${h % 12 || 12}:${mm} ${h < 12 ? "AM" : "PM"}`;
};

const moveNow = (): void => {
    const grid = gridOf(document);
    const now = grid && one(".now", grid);
    if (!grid || !now) return;
    const parts = Object.fromEntries(
        new Intl.DateTimeFormat("en-CA", {
            timeZone: grid.dataset.tz,
            year: "numeric",
            month: "2-digit",
            day: "2-digit",
            hour: "2-digit",
            minute: "2-digit",
            hourCycle: "h23",
        })
            .formatToParts(new Date())
            .map((x) => [x.type, x.value]),
    );
    if (`${parts.year}-${parts.month}-${parts.day}` !== grid.dataset.today) {
        if (!one("dialog[open]")) location.reload();
        return;
    }
    const minutes = Number(parts.hour) * 60 + Number(parts.minute);
    const row = Math.floor(minutes / SLOT_MINUTES) + 1;
    setClass(now, "gr-", row);
    const label = one(".now-label", grid);
    if (!label) return;
    setClass(label, "gr-", row);
    label.textContent = clock(grid, minutes);
    for (const h of all(".hour", grid)) {
        h.classList.toggle("near", Math.abs(h.offsetTop - label.offsetTop) < 15);
    }
};

export const startNow = (): void => {
    window.setInterval(moveNow, 30000);
    document.addEventListener("visibilitychange", () => {
        if (!document.hidden) moveNow();
    });
};
