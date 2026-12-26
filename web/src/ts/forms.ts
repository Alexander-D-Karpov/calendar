import { all, enhance, formBody, fragment, one, session, target, zone } from "./dom";

type Field = HTMLInputElement | HTMLSelectElement | null;
const field = (form: HTMLFormElement, name: string): Field => {
    const f = form.elements.namedItem(name);
    return f instanceof HTMLInputElement || f instanceof HTMLSelectElement ? f : null;
};

const valueOf = (form: HTMLFormElement, name: string): string => new FormData(form).get(name)?.toString() ?? "";

/** Shows what only matters for one choice: data-show-when="name=value". */
const showWhen = (form: HTMLFormElement): void => {
    const parts = all("[data-show-when]", form);
    if (!parts.length) return;
    const sync = (): void =>
        parts.forEach((el) => {
            const [name, value] = (el.dataset.showWhen ?? "").split("=");
            el.hidden = valueOf(form, name) !== value;
        });
    form.addEventListener("change", sync);
    sync();
};

const dates = (form: HTMLFormElement): void => {
    const start = field(form, "start_date");
    const end = field(form, "end_date");
    start?.addEventListener("change", () => {
        if (end && (!end.value || end.value < start.value)) end.value = start.value;
    });
    const allDay = field(form, "all_day");
    if (!(allDay instanceof HTMLInputElement)) return;
    const sync = (): void => all("[data-timed]", form).forEach((el) => (el.hidden = allDay.checked));
    allDay.addEventListener("change", sync);
    sync();
};

/** Moving the start keeps the length of the event. */
const times = (form: HTMLFormElement): void => {
    const [start, end] = [field(form, "start_time"), field(form, "end_time")];
    if (!start || !end) return;
    const mins = (v: string): number => {
        const [h, m] = v.split(":").map(Number);
        return h * 60 + m;
    };
    let was = mins(start.value);
    start.addEventListener("change", () => {
        const now = mins(start.value);
        const length = mins(end.value) - was;
        if (!Number.isNaN(now) && !Number.isNaN(length) && length > 0) {
            const e = (now + length) % 1440;
            end.value = `${String(Math.floor(e / 60)).padStart(2, "0")}:${String(e % 60).padStart(2, "0")}`;
            end.dispatchEvent(new Event("change", { bubbles: true }));
        }
        was = now;
    });
};

/** Asks who of the chosen people is busy at the chosen time. */
const clash = (form: HTMLFormElement): void => {
    const box = one("[data-clash]", form);
    if (!box) return;
    let last = 0;
    const ask = async (): Promise<void> => {
        const turn = ++last;
        if (!valueOf(form, "with") && !box.dataset.always) {
            box.replaceChildren();
            return;
        }
        const res = await fragment(`${box.dataset.clash}?${formBody(form)}`).catch(() => null);
        if (res?.ok && turn === last) box.innerHTML = await res.text();
    };
    form.addEventListener("change", (e) => {
        const name = (e.target as HTMLInputElement).name;
        if (name === "with" || name === "all_day" || /_(date|time)$/.test(name)) void ask();
    });
    void ask();
};

const autosubmit = (form: HTMLFormElement): void => {
    all("[data-noscript]", form).forEach((el) => (el.hidden = true));
    form.addEventListener("change", () => {
        const pop = form.closest<HTMLDetailsElement>("details[data-pop]");
        // The page is about to load again; the list it came from should stay open.
        if (pop?.dataset.pop) session.set("pop", pop.dataset.pop);
        form.requestSubmit();
    });
};

const copyButtons = (root: ParentNode): void =>
    all<HTMLButtonElement>("button[data-copy]", root).forEach((button) => {
        if (!navigator.clipboard) return;
        button.hidden = false;
        const label = one("[data-label]", button) ?? button;
        const text = label.textContent;
        button.addEventListener("click", async () => {
            await navigator.clipboard.writeText(button.dataset.copy ?? "");
            label.textContent = "Copied";
            window.setTimeout(() => (label.textContent = text), 2000);
        });
    });

/** Popovers are <details>, so they work without a script; this closes them like a menu. */
const popovers = (): void => {
    const opened = (): HTMLDetailsElement[] => all<HTMLDetailsElement>("details[data-pop][open]");
    const keep = session.get("pop");
    session.set("pop", "");
    if (keep) one<HTMLDetailsElement>(`details[data-pop="${keep}"]`)?.setAttribute("open", "");
    document.addEventListener("click", (e) => {
        const inside = target(e)?.closest("details[data-pop]");
        opened().forEach((d) => d !== inside && d.removeAttribute("open"));
    });
    document.addEventListener("keydown", (e) => {
        if (e.key !== "Escape" || one("dialog[open]")) return;
        opened().forEach((d) => {
            d.removeAttribute("open");
            one("summary", d)?.focus();
        });
    });
};

export const startForms = (): void => {
    enhance((root) => {
        all<HTMLFormElement>("form", root).forEach((form) => {
            showWhen(form);
            if (form.matches("[data-event]")) {
                dates(form);
                times(form);
                clash(form);
            }
            if (form.matches("[data-autosubmit]")) autosubmit(form);
        });
        all<HTMLInputElement>("input[data-timezone]", root).forEach((i) => (i.value ||= zone()));
        copyButtons(root);
    });
    document.addEventListener("change", (e) => {
        const jump = target(e)?.closest<HTMLSelectElement>("select[data-jump]");
        if (jump) location.assign(jump.value);
    });
    document.addEventListener(
        "submit",
        (e) => {
            const text = (e.target as HTMLElement).dataset.confirm;
            if (!text || window.confirm(text)) return;
            e.preventDefault();
            e.stopImmediatePropagation();
        },
        true,
    );
    popovers();
};

