import { cookie, enhanced, fragment, isPhone, one, PHONE, session, setCookie, zone } from "./dom";
import { flash } from "./flash";
import { closeDialog, dialogOpen } from "./dialog";
import { gridOf, keepScroll, placeGrid } from "./grid";

let region: HTMLElement | null = null;
let busy = false;
let again = false;

/**
 * Swaps the live region for a freshly rendered one instead of reloading the
 * page, and keeps the scroll position of the grid. Everything that changes data
 * goes through here: a drop, a dialog, the websocket.
 */
export const refresh = async (): Promise<void> => {
    if (!region) {
        location.reload();
        return;
    }
    if (busy) {
        again = true;
        return;
    }
    busy = true;
    try {
        const res = await fragment(location.href, { cache: "no-store" });
        if (res.redirected || res.status === 404) {
            location.reload();
            return;
        }
        if (!res.ok) return;
        const tpl = document.createElement("template");
        tpl.innerHTML = await res.text();
        const next = one("[data-live]", tpl.content);
        if (!next) return;
        const scroll = keepScroll(region);
        region.replaceWith(next);
        region = next;
        const grid = gridOf(next);
        if (grid) placeGrid(grid, scroll);
        enhanced(next);
    } catch {
        // Offline: what is on screen is still the best there is.
    } finally {
        busy = false;
        if (again) {
            again = false;
            void refresh();
        }
    }
};

interface Message {
    type: "reload" | "refresh" | "notice";
    title: string;
    body?: string;
    url?: string;
    tag?: string;
}

const notify = (msg: Message): void => {
    if (typeof Notification === "function" && Notification.permission === "granted") {
        try {
            const n = new Notification(msg.title, { body: msg.body ?? "", tag: msg.tag ?? "calendar" });
            n.addEventListener("click", () => {
                window.focus();
                if (msg.url) location.assign(msg.url);
            });
            return;
        } catch {
            // Android only shows notifications from a service worker.
        }
    }
    flash({ kind: "info", text: msg.body ? `${msg.title}, ${msg.body}` : msg.title });
};

const listen = (): void => {
    let socket: WebSocket | null = null;
    let retry = 1000;
    let timer = 0;
    const connect = (): void => {
        if (!region) return;
        const u = new URL(region.dataset.live ?? "", location.href);
        u.protocol = u.protocol === "https:" ? "wss:" : "ws:";
        u.searchParams.set("since", region.dataset.seq ?? "0");
        const ws = (socket = new WebSocket(u));
        let opened = false;
        ws.addEventListener("open", () => {
            opened = true;
            retry = 1000;
        });
        ws.addEventListener("message", (e) => {
            let msg: Message;
            try {
                msg = JSON.parse(e.data as string) as Message;
            } catch {
                return;
            }
            if (msg.type === "reload") location.reload();
            else if (msg.type === "notice") notify(msg);
            else if (msg.type === "refresh") {
                window.clearTimeout(timer);
                timer = window.setTimeout(() => void refresh(), 200);
            }
        });
        ws.addEventListener("close", () => {
            if (socket === ws) socket = null;
            if (!opened) void refresh();
            window.setTimeout(() => {
                if (!socket && !document.hidden) connect();
            }, retry);
            retry = Math.min(retry * 2, 30000);
        });
    };
    connect();
    document.addEventListener("visibilitychange", () => {
        if (!document.hidden && !socket) connect();
    });
};

/** Tells the server how big the window is, since the server does the layout. */
const fit = (): void => {
    const [w, h] = [window.innerWidth, window.innerHeight];
    setCookie("vp", `${w}x${h}`);
    const [sw, sh] = (region?.dataset.viewport ?? "").split("x").map(Number);
    if (!region || !sw || !cookie("vp")) return;
    if (sw < PHONE !== isPhone()) {
        if (session.get("vp") === `${w}`) return;
        session.set("vp", `${w}`);
        if (dialogOpen()) closeDialog();
        location.reload();
        return;
    }
    // The height of a phone changes whenever its address bar hides.
    if (gridOf(region) && (Math.abs(sw - w) > 8 || (!isPhone() && Math.abs(sh - h) > 24))) void refresh();
};

export const startLive = (): void => {
    region = one("[data-live]");
    const grid = region && gridOf(region);
    if (grid) placeGrid(grid);
    const tz = zone();
    if (tz) setCookie("tz", encodeURIComponent(tz));
    fit();
    if (region?.dataset.zone && tz && region.dataset.zone !== tz && cookie("tz")) void refresh();
    let timer = 0;
    window.addEventListener("resize", () => {
        window.clearTimeout(timer);
        timer = window.setTimeout(fit, 200);
    });
    if (region?.dataset.live && typeof WebSocket === "function") listen();
};
