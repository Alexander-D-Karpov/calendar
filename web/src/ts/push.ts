import { one, post } from "./dom";

const encode = (buf: ArrayBuffer | null): string =>
    btoa(String.fromCharCode(...new Uint8Array(buf ?? new ArrayBuffer(0))))
        .replace(/\+/g, "-")
        .replace(/\//g, "_")
        .replace(/=+$/, "");

const decode = (key: string): Uint8Array<ArrayBuffer> => {
    const raw = atob((key + "=".repeat((4 - (key.length % 4)) % 4)).replace(/-/g, "+").replace(/_/g, "/"));
    const out = new Uint8Array(raw.length);
    for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
    return out;
};

const send = async (action: string, sub: PushSubscription): Promise<void> => {
    const body = new URLSearchParams({
        endpoint: sub.endpoint,
        p256dh: encode(sub.getKey("p256dh")),
        auth: encode(sub.getKey("auth")),
    });
    const res = await post(action, body);
    if (!res.ok) throw new Error("the server refused the subscription");
};

export const startPush = (): void => {
    const root = one("[data-push]");
    if (!root) return;
    const show = (what: string): HTMLElement | null => {
        const el = one(`[data-push-${what}]`, root);
        if (el) el.hidden = false;
        return el;
    };
    const fail = (text: string, err: unknown): void => {
        const box = show("error");
        if (box) box.textContent = `${text}: ${err instanceof Error ? err.message : err}`;
    };
    if (!("serviceWorker" in navigator) || !("PushManager" in window) || !("Notification" in window)) {
        show("unsupported");
        return;
    }
    if (Notification.permission === "denied") {
        show("denied");
        return;
    }
    const start = async (): Promise<void> => {
        const reg = await navigator.serviceWorker.register("/sw.js", { scope: "/" });
        const existing = await reg.pushManager.getSubscription();
        if (existing && Notification.permission === "granted") {
            show("on");
            return;
        }
        const enable = show("enable") as HTMLButtonElement | null;
        enable?.addEventListener("click", async () => {
            enable.disabled = true;
            try {
                if ((await Notification.requestPermission()) !== "granted") {
                    show("denied");
                    return;
                }
                const sub =
                    existing ??
                    (await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: decode(root.dataset.key ?? "") }));
                await send(root.dataset.action ?? "", sub);
                location.reload();
            } catch (err) {
                fail("Could not enable notifications", err);
            } finally {
                enable.disabled = false;
            }
        });
    };
    start().catch((err: unknown) => fail("Service worker registration failed", err));
};
