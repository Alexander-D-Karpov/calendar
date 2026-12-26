// The service worker only shows reminders. Its types are declared here because
// the page and the worker cannot share one TypeScript lib.
interface ShownNotification extends Event {
    notification: Notification;
    waitUntil(p: Promise<unknown>): void;
}
interface PushMessage extends Event {
    data: { json(): unknown } | null;
    waitUntil(p: Promise<unknown>): void;
}
interface WorkerClient {
    url: string;
    focus(): Promise<unknown>;
}
interface Worker {
    addEventListener(type: "install", fn: () => void): void;
    addEventListener(type: "activate" | "push", fn: (e: PushMessage) => void): void;
    addEventListener(type: "notificationclick", fn: (e: ShownNotification) => void): void;
    skipWaiting(): Promise<void>;
    clients: {
        claim(): Promise<void>;
        matchAll(o: { type: "window"; includeUncontrolled: boolean }): Promise<WorkerClient[]>;
        openWindow(url: string): Promise<unknown>;
    };
    registration: ServiceWorkerRegistration;
}

const worker = self as unknown as Worker;
const ICON = "/static/img/favicon.svg";

worker.addEventListener("install", () => void worker.skipWaiting());
worker.addEventListener("activate", (e) => e.waitUntil(worker.clients.claim()));

worker.addEventListener("push", (e) => {
    let d: { title?: string; body?: string; tag?: string; url?: string } = {};
    try {
        d = (e.data?.json() ?? {}) as typeof d;
    } catch {
        // A push without a readable body still has to show something.
    }
    e.waitUntil(
        worker.registration.showNotification(d.title || "Calendar", {
            body: d.body ?? "",
            tag: d.tag || "calendar",
            data: { url: d.url || "/" },
            badge: ICON,
            icon: ICON,
        }),
    );
});

worker.addEventListener("notificationclick", (e) => {
    e.notification.close();
    const url = (e.notification.data as { url?: string } | null)?.url || "/";
    e.waitUntil(
        worker.clients
            .matchAll({ type: "window", includeUncontrolled: true })
            .then((list) => list.find((c) => c.url === url)?.focus() ?? worker.clients.openWindow(url)),
    );
});

export {};
