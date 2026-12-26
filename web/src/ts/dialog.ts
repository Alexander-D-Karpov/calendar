import { enhanced, formBody, fragment, isPhone, one, post, target } from "./dom";
import { flashFrom, flashLater } from "./flash";
import { refresh } from "./live";

const GAP = 8;

let dlg: HTMLDialogElement | null = null;
let anchor: DOMRect | null = null;
let onClose: (() => void) | null = null;

export const dialogOpen = (): boolean => Boolean(dlg?.open);
export const closeDialog = (): void => dlg?.close();

/** Beside what was clicked: right of it, else left, else wherever there is room. */
const place = (): void => {
    if (!dlg?.open) return;
    const s = dlg.style;
    if (!anchor || isPhone()) {
        s.left = s.top = "";
        return;
    }
    const { width: w, height: h } = dlg.getBoundingClientRect();
    let left = anchor.right + GAP;
    if (left + w > innerWidth - GAP) left = anchor.left - w - GAP;
    if (left < GAP) left = Math.max(GAP, innerWidth - w - GAP);
    s.left = `${left}px`;
    s.top = `${Math.max(GAP, Math.min(anchor.top, innerHeight - h - GAP))}px`;
};

const build = (): HTMLDialogElement => {
    const d = document.createElement("dialog");
    // A click outside closes, but only when the press started outside too: the
    // time list may hang over the edge and hides itself on mousedown.
    let outside = false;
    d.addEventListener("pointerdown", (e) => (outside = e.target === d));
    d.addEventListener("click", (e) => {
        if (e.target === d && outside) d.close();
    });
    d.addEventListener("close", () => {
        d.replaceChildren();
        onClose?.();
        onClose = null;
    });
    d.addEventListener("submit", (e) => void submit(e));
    new ResizeObserver(place).observe(d);
    window.addEventListener("resize", place);
    document.body.append(d);
    return d;
};

const show = (html: string): void => {
    dlg ??= build();
    dlg.className = anchor ? "modal anchored" : "modal";
    const body = document.createElement("div");
    body.className = "modal-body";
    body.innerHTML = html;
    dlg.replaceChildren(body);
    enhanced(body);
    if (!dlg.open) dlg.showModal();
    place();
    one("[autofocus]", body)?.focus();
};

const fail = (what: string): void => {
    const p = document.createElement("p");
    p.className = "form-error";
    p.setAttribute("role", "alert");
    p.textContent = `${what}. Reload the page and try again.`;
    if (dlg) one(".modal-body", dlg)?.prepend(p);
};

const samePage = (u: URL): boolean => u.origin === location.origin && u.pathname === location.pathname && u.search === location.search;

const handle = async (res: Response, onError: (status: number) => void): Promise<void> => {
    const loc = res.headers.get("X-Location");
    if (loc) {
        const to = new URL(loc, location.href);
        if (samePage(to) && one("[data-live]")) {
            closeDialog();
            flashFrom(res);
            await refresh();
            return;
        }
        flashLater(res);
        if (samePage(to)) {
            history.replaceState(null, "", to);
            location.reload();
        } else location.assign(to);
        return;
    }
    if (res.redirected) {
        location.assign(res.url);
        return;
    }
    const html = (res.headers.get("Content-Type") ?? "").startsWith("text/html");
    if (html && (res.ok || res.status === 412 || res.status === 422)) show(await res.text());
    else onError(res.status);
};

/** Opens a page of ours as a dialog, next to an element when one is given. */
export const openDialog = async (url: string, near?: Element | null, closed?: () => void): Promise<void> => {
    if (near) anchor = near.getBoundingClientRect();
    else if (!dialogOpen()) anchor = null;
    try {
        await handle(await fragment(url), () => location.assign(url));
        if (closed) {
            if (dialogOpen()) onClose = closed;
            else closed();
        }
    } catch {
        location.assign(url);
    }
};

const submit = async (e: SubmitEvent): Promise<void> => {
    const form = e.target;
    if (!(form instanceof HTMLFormElement) || form.method !== "post" || e.defaultPrevented) return;
    e.preventDefault();
    const buttons = [...form.querySelectorAll<HTMLButtonElement>("button:not([type=button])")];
    const body = formBody(form, e.submitter);
    buttons.forEach((b) => (b.disabled = true));
    try {
        await handle(await post(form.action, body), (status) => fail(`The server answered ${status}`));
    } catch {
        fail("No connection");
    } finally {
        buttons.forEach((b) => (b.disabled = false));
    }
};

export const startDialogs = (): void => {
    document.addEventListener("click", (e) => {
        if (e.defaultPrevented || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
        const el = target(e);
        if (!el || el.closest("[data-toggle]")) return;
        const closer = el.closest("[data-close]");
        if (closer && dlg?.contains(closer)) {
            e.preventDefault();
            closeDialog();
            return;
        }
        const link = el.closest<HTMLAnchorElement>("a[data-dialog]");
        if (!link) return;
        e.preventDefault();
        void openDialog(link.href, link.closest("[data-live]") ? link : null);
    });
};

