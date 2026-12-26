import { all, csrf, one, session, typing } from "./dom";

export interface Flash {
    kind: string;
    text: string;
    undo?: string;
}

const KINDS = ["ok", "error", "info"];
const STAY = 6000;
let timer = 0;

export const flash = ({ kind, text, undo }: Flash): void => {
    if (!text || !KINDS.includes(kind)) return;
    all("body > .flash").forEach((el) => el.remove());
    const el = document.createElement("div");
    el.className = "flash flash-" + kind;
    el.setAttribute("role", "status");
    el.append(text);
    if (undo) {
        const form = document.createElement("form");
        form.method = "post";
        form.action = "/undo/" + undo;
        form.dataset.undo = "";
        const token = document.createElement("input");
        token.type = "hidden";
        token.name = "csrf_token";
        token.value = csrf();
        const button = document.createElement("button");
        button.className = "btn btn-small";
        button.textContent = "Undo";
        form.append(token, button);
        el.append(form);
    }
    document.body.append(el);
    leave(el);
};

const leave = (el: HTMLElement): void => {
    window.clearTimeout(timer);
    if (el.classList.contains("flash-error")) return;
    timer = window.setTimeout(() => (el.matches(":hover, :focus-within") ? leave(el) : el.remove()), STAY);
};

const read = (res: Response): Flash | null => {
    const [kind, undo, ...text] = (res.headers.get("X-Flash") ?? "").split(":");
    if (!text.length) return null;
    try {
        return { kind, undo, text: decodeURIComponent(text.join(":")) };
    } catch {
        return null;
    }
};

export const flashFrom = (res: Response): void => {
    const f = read(res);
    if (f) flash(f);
};

/** Keeps the message of a response for the page that is about to load. */
export const flashLater = (res: Response): void => {
    const f = read(res);
    if (f) session.set("flash", JSON.stringify(f));
};

export const startFlash = (): void => {
    const pending = session.get("flash");
    session.set("flash", "");
    const shown = one("body > .flash");
    if (pending) flash(JSON.parse(pending) as Flash);
    else if (shown) leave(shown);

    document.addEventListener("keydown", (e) => {
        if (!(e.ctrlKey || e.metaKey) || e.key.toLowerCase() !== "z" || e.shiftKey || e.defaultPrevented || typing(e)) return;
        const form = one<HTMLFormElement>(".flash form[data-undo]");
        if (!form) return;
        e.preventDefault();
        form.requestSubmit();
    });
};
