import { all, one, post, target } from "./dom";
import { openDialog } from "./dialog";
import { flashFrom } from "./flash";
import { classNum, clock, setClass, SLOT_MINUTES, SLOTS } from "./grid";
import { refresh } from "./live";

const SNAP = 3; // quarter of an hour, Alt gives the full five minutes
const MIN_SPAN = 2;
const START = 4; // pixels before a press becomes a drag

type Mode = "move" | "start" | "end";

interface Drag {
    pointer: number;
    grid: HTMLElement;
    cols: HTMLElement[];
    source: HTMLElement | null; // the event, or nothing when a new one is drawn
    slot: HTMLAnchorElement | null;
    ghost: HTMLElement | null;
    mode: Mode;
    moment: boolean;
    x: number;
    y: number;
    grab: number; // rows between the top of the event and the pointer
    row0: number;
    span0: number;
    col0: number;
    row: number;
    span: number;
    col: number;
}

let drag: Drag | null = null;
let ended = 0;

const clamp = (v: number, lo: number, hi: number): number => Math.min(Math.max(v, lo), hi);
const snap = (row: number, fine: boolean): number => {
    const step = fine ? 1 : SNAP;
    return Math.round((row - 1) / step) * step + 1;
};

/** Hours that are folded away take no height, so rows are counted from the first one on screen. */
const rowAt = (d: Drag, y: number): number => {
    const col = d.cols[d.col];
    const rect = col.getBoundingClientRect();
    const hidden = Number(d.grid.dataset.from ?? 0) * (60 / SLOT_MINUTES);
    return hidden + ((y - rect.top) / rect.height) * (SLOTS - hidden) + 1;
};

const colAt = (d: Drag, x: number): number => {
    const i = d.cols.findIndex((c) => x < c.getBoundingClientRect().right);
    return i < 0 ? d.cols.length - 1 : i;
};

const makeGhost = (d: Drag): HTMLElement => {
    const el = document.createElement("div");
    el.className = "ev ghost x-0 w-200";
    const time = document.createElement("span");
    time.className = "ev-time";
    const title = document.createElement("span");
    title.className = "ev-title";
    title.textContent = d.source ? (one(".ev-title", d.source)?.textContent ?? "") : "New event";
    el.append(time, " ", title);
    return el;
};

const draw = (d: Drag): void => {
    d.ghost ??= makeGhost(d);
    setClass(d.ghost, "gr-", d.row);
    setClass(d.ghost, "gs-", Math.max(d.span, d.moment ? SNAP : 1));
    const from = clock(d.grid, (d.row - 1) * SLOT_MINUTES);
    const time = one(".ev-time", d.ghost);
    if (time) time.textContent = d.moment ? from : `${from}–${clock(d.grid, (d.row + d.span - 1) * SLOT_MINUTES)}`;
    if (d.ghost.parentElement !== d.cols[d.col]) d.cols[d.col].append(d.ghost);
    d.grid.classList.add("dragging");
    d.source?.classList.add("dragged");
};

const stop = (): Drag | null => {
    const d = drag;
    drag = null;
    if (!d) return null;
    d.grid.classList.remove("dragging");
    if (d.ghost) ended = Date.now();
    return d;
};

const clear = (d: Drag): void => {
    d.ghost?.remove();
    d.source?.classList.remove("dragged");
};

const down = (e: PointerEvent): void => {
    // A finger on an event scrolls the page, so touch is left out.
    if (e.button !== 0 || e.pointerType === "touch" || drag) return;
    const el = target(e);
    const col = el?.closest<HTMLElement>(".grid-col");
    const grid = col?.closest<HTMLElement>(".grid");
    if (!el || !col || !grid || el.closest("[data-toggle]")) return;
    const source = el.closest<HTMLElement>("[data-move]");
    const slot = source ? null : el.closest<HTMLAnchorElement>("a.slot[href]");
    if (!source && !slot) return;
    const cols = all(".grid-col", grid);
    const at = cols.indexOf(col);
    const moment = Boolean(source?.closest(".point"));
    const placed = source?.closest(".point") ?? source ?? slot!;
    const row = classNum(placed, "gr-");
    const span = source ? (moment ? 0 : classNum(source, "gs-") || 1) : MIN_SPAN;
    drag = {
        pointer: e.pointerId,
        grid,
        cols,
        source,
        slot,
        ghost: null,
        mode: source ? ((el.closest<HTMLElement>("[data-grip]")?.dataset.grip as Mode | undefined) ?? "move") : "end",
        moment,
        x: e.clientX,
        y: e.clientY,
        grab: 0,
        row0: row,
        span0: span,
        col0: at,
        row,
        span,
        col: at,
    };
    const y = rowAt(drag, e.clientY);
    if (source) drag.grab = y - row;
    else drag.row = drag.row0 = snap(Math.floor(y - SNAP / 2 + 0.5), e.altKey);
};

const move = (e: PointerEvent): void => {
    const d = drag;
    if (!d || e.pointerId !== d.pointer) return;
    if (!d.ghost && Math.abs(e.clientX - d.x) < START && Math.abs(e.clientY - d.y) < START) return;
    const y = rowAt(d, e.clientY);
    const end = d.row0 + d.span0;
    if (d.mode === "start") {
        d.row = clamp(snap(y, e.altKey), 1, end - 1);
        d.span = end - d.row;
    } else if (d.mode === "end") {
        const least = d.source ? 1 : MIN_SPAN;
        d.span = clamp(snap(y, e.altKey), d.row0 + least, SLOTS + 1) - d.row0;
    } else {
        d.row = clamp(snap(y - d.grab, e.altKey), 1, SLOTS - Math.max(d.span0, 1) + 1);
        d.col = colAt(d, e.clientX);
    }
    draw(d);
};

/** The grid runs to midnight, so an end past the last row is 00:00 of the next day. */
const stamp = (d: Drag, row: number): string => {
    const minutes = (row - 1) * SLOT_MINUTES;
    const day = new Date(`${d.cols[d.col].dataset.date}T00:00:00Z`);
    day.setUTCMinutes(minutes);
    return day.toISOString().slice(0, 16);
};

const drop = async (d: Drag, source: HTMLElement): Promise<void> => {
    if (d.row === d.row0 && d.col === d.col0 && d.span === d.span0) {
        clear(d);
        return;
    }
    const body = new URLSearchParams();
    if (d.mode !== "end") body.set("start", stamp(d, d.row));
    // Without an end the server keeps the duration, which is right for a move only.
    if (d.mode !== "move") body.set("end", stamp(d, d.row + d.span));
    if (source.dataset.instance) body.set("instance", source.dataset.instance);
    try {
        flashFrom(await post(source.dataset.move ?? "", body));
        await refresh();
    } catch {
        location.reload();
    }
    clear(d);
};

const up = (e: PointerEvent): void => {
    if (!drag || e.pointerId !== drag.pointer) return;
    const d = stop();
    if (!d?.ghost) return;
    if (d.source) {
        void drop(d, d.source);
        return;
    }
    e.preventDefault();
    const u = new URL(d.slot!.href);
    u.searchParams.set("time", stamp(d, d.row).slice(11));
    u.searchParams.set("end", stamp(d, d.row + d.span).slice(11));
    // The block stays where it was drawn until the card is closed.
    void openDialog(u.href, d.ghost, () => clear(d));
};

export const startDrag = (): void => {
    document.addEventListener("pointerdown", down);
    document.addEventListener("pointermove", move);
    document.addEventListener("pointerup", up);
    document.addEventListener("pointercancel", () => {
        const d = stop();
        if (d) clear(d);
    });
    // Links are dragged natively, which would cancel the pointer events.
    document.addEventListener("dragstart", (e) => {
        if (target(e)?.closest("[data-move], .slot")) e.preventDefault();
    });
    // A drag ends with a click that would open the event.
    document.addEventListener(
        "click",
        (e) => {
            if (Date.now() - ended > 300) return;
            ended = 0;
            e.preventDefault();
            e.stopPropagation();
        },
        true,
    );
};
