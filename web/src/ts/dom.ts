export const all = <T extends Element = HTMLElement>(sel: string, root: ParentNode = document): T[] => [...root.querySelectorAll<T>(sel)];
export const one = <T extends Element = HTMLElement>(sel: string, root: ParentNode = document): T | null => root.querySelector<T>(sel);

export const target = (e: Event): Element | null => (e.target instanceof Element ? e.target : null);

export const PHONE = 720;
export const isPhone = (): boolean => window.innerWidth < PHONE;

export const csrf = (): string => one<HTMLMetaElement>('meta[name="csrf-token"]')?.content ?? "";

/** Runs setup for everything on the page and for every fragment added later. */
const setups: ((root: ParentNode) => void)[] = [];
export const enhance = (setup: (root: ParentNode) => void): void => {
    setups.push(setup);
    setup(document);
};
export const enhanced = (root: ParentNode): void => setups.forEach((s) => s(root));

/** True when a plain key press belongs to the page and not to a field or a dialog. */
export const pageKey = (e: KeyboardEvent): boolean =>
    !e.ctrlKey && !e.metaKey && !e.altKey && !e.defaultPrevented && !typing(e) && !one("dialog[open]");
export const typing = (e: Event): boolean => Boolean(target(e)?.closest("input, textarea, select, [contenteditable]"));

/** Asks the server for a piece of a page. The header is what makes it a piece. */
export const fragment = (url: string, init: RequestInit = {}): Promise<Response> =>
    fetch(url, { credentials: "same-origin", ...init, headers: { "X-Fragment": "1", ...init.headers } });

export const post = (url: string, body: URLSearchParams = new URLSearchParams()): Promise<Response> =>
    fragment(url, {
        method: "POST",
        headers: { "X-CSRF-Token": csrf(), "Content-Type": "application/x-www-form-urlencoded" },
        body,
    });

export const formBody = (form: HTMLFormElement, by?: HTMLElement | null): URLSearchParams => {
    const out = new URLSearchParams();
    for (const [k, v] of new FormData(form, by ?? undefined)) if (typeof v === "string") out.append(k, v);
    return out;
};

export const zone = (): string => {
    try {
        return Intl.DateTimeFormat().resolvedOptions().timeZone || "";
    } catch {
        return "";
    }
};

export const cookie = (name: string): string =>
    document.cookie.split("; ").find((c) => c.startsWith(name + "="))?.slice(name.length + 1) ?? "";
export const setCookie = (name: string, value: string): void => {
    const secure = location.protocol === "https:" ? "; Secure" : "";
    document.cookie = `${name}=${value}; Path=/; Max-Age=31536000; SameSite=Lax${secure}`;
};

/** Session storage that shrugs when the browser forbids it. */
export const session = {
    get(key: string): string {
        try {
            return sessionStorage.getItem(key) ?? "";
        } catch {
            return "";
        }
    },
    set(key: string, value: string): void {
        try {
            if (value) sessionStorage.setItem(key, value);
            else sessionStorage.removeItem(key);
        } catch {
            // Nothing depends on it surviving.
        }
    },
};
