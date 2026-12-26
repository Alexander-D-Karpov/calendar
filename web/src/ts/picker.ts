import { all, enhance } from "./dom";

// Upgrades native date and time inputs into ones that can be typed into. The
// native control stays in the form and keeps its name and value format, so a
// failure here leaves the browser's own picker instead of a broken form.

const TIME_STEP = 15;
const WEEKDAYS = ["Mo", "Tu", "We", "Th", "Fr", "Sa", "Su"];
const SHEET = "(max-width: 30rem)";

interface Popup {
    el: HTMLElement;
    input: HTMLInputElement;
    onKey: (e: KeyboardEvent) => void;
}

let shown: Popup | null = null;

const pad = (n: number): string => String(n).padStart(2, "0");
const hhmm = (minutes: number): string => `${pad(Math.floor(minutes / 60) % 24)}:${pad(minutes % 60)}`;
const iso = (d: Date): string => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
const monthOf = new Intl.DateTimeFormat("en", { month: "long", year: "numeric" });

const parseDate = (s: string): Date | null => {
    const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(s.trim());
    return m ? new Date(+m[1], +m[2] - 1, +m[3]) : null;
};

/** Accepts what people type: 9, 930, 9:5, 9 pm, 21.30. */
const parseTime = (raw: string): number | null => {
    const m = /^(\d{1,2})(?:[:.\s]?(\d{1,2}))?\s*(am|pm)?$/.exec(raw.trim().toLowerCase());
    if (!m) return null;
    let h = Number(m[1]);
    let min = Number(m[2] ?? 0);
    if (/^\d{3}/.test(raw.trim())) {
        const digits = raw.replace(/\D/g, "");
        h = Number(digits.slice(0, -2));
        min = Number(digits.slice(-2));
    }
    if (m[3] === "pm" && h < 12) h += 12;
    if (m[3] === "am" && h === 12) h = 0;
    return h > 23 || min > 59 ? null : h * 60 + min;
};

const hide = (): void => {
    if (!shown) return;
    const { el, input } = shown;
    shown = null;
    el.removeAttribute("data-open");
    el.style.top = el.style.left = el.style.minWidth = "";
    input.setAttribute("aria-expanded", "false");
};

/** Pinned to the window, because a dialog that scrolls would cut it off. */
const reveal = (el: HTMLElement, input: HTMLInputElement, onKey: Popup["onKey"]): void => {
    if (shown && shown.el !== el) hide();
    el.setAttribute("data-open", "");
    input.setAttribute("aria-expanded", "true");
    shown = { el, input, onKey };
    if (window.matchMedia(SHEET).matches) return;
    const at = input.getBoundingClientRect();
    // A dialog with a transform or a filter is the frame for fixed children.
    el.style.left = "0";
    el.style.top = "0";
    const frame = el.getBoundingClientRect();
    el.style.minWidth = `${at.width}px`;
    const h = el.offsetHeight;
    const w = el.offsetWidth;
    const below = innerHeight - at.bottom >= h + 8 || at.top < h;
    el.style.left = `${Math.min(at.left, innerWidth - w - 8) - frame.left}px`;
    el.style.top = `${(below ? Math.min(at.bottom + 4, Math.max(4, innerHeight - h - 4)) : at.top - h - 4) - frame.top}px`;
};

const wrap = (input: HTMLInputElement, size: number, placeholder: string): { box: HTMLElement; pop: HTMLElement } => {
    const box = document.createElement("span");
    box.className = "pick";
    input.before(box);
    const pop = document.createElement("div");
    pop.className = "pick-pop";
    box.append(input, pop);
    input.type = "text";
    input.autocomplete = "off";
    input.spellcheck = false;
    input.size = size;
    input.placeholder ||= placeholder;
    input.setAttribute("role", "combobox");
    input.setAttribute("aria-expanded", "false");
    return { box, pop };
};

const commit = (input: HTMLInputElement, value: string): void => {
    input.value = value;
    input.dispatchEvent(new Event("change", { bubbles: true }));
    hide();
};

const button = (cls: string, text: string, onClick: () => void): HTMLButtonElement => {
    const b = document.createElement("button");
    b.type = "button";
    b.className = cls;
    b.textContent = text;
    b.addEventListener("click", onClick);
    return b;
};

const lengthOf = (minutes: number): string => {
    const [h, m] = [Math.floor(minutes / 60), minutes % 60];
    return [h && `${h} h`, m && `${m} min`].filter(Boolean).join(" ");
};

const enhanceTime = (input: HTMLInputElement): void => {
    const { pop } = wrap(input, 5, "--:--");
    input.inputMode = "numeric";
    const list = document.createElement("ul");
    list.className = "pick-list";
    list.setAttribute("role", "listbox");
    pop.append(list);
    const start = input.name === "end_time" ? input.form?.querySelector<HTMLInputElement>('input[name="start_time"]') : null;
    let active = -1;
    // Only typing narrows the list: a field that already has a value must still
    // offer every other time.
    let typed = false;

    const items = (): HTMLElement[] => all(".pick-opt", list);
    const mark = (i: number, scroll = true): void => {
        const opts = items();
        if (!opts.length) return;
        active = Math.max(0, Math.min(i, opts.length - 1));
        opts.forEach((el, n) => el.classList.toggle("is-active", n === active));
        if (scroll) opts[active].scrollIntoView({ block: "nearest" });
    };

    const render = (): void => {
        const base = start ? parseTime(start.value) : null;
        const filter = typed ? input.value.trim() : "";
        list.replaceChildren();
        for (let m = 0; m < 1440; m += TIME_STEP) {
            const value = hhmm(m);
            if ((base !== null && m <= base) || !value.startsWith(filter)) continue;
            const li = document.createElement("li");
            li.className = "pick-opt";
            li.setAttribute("role", "option");
            li.setAttribute("aria-selected", String(value === input.value));
            li.dataset.value = value;
            li.append(value);
            if (base !== null) {
                const note = document.createElement("span");
                note.className = "muted";
                note.textContent = lengthOf(m - base);
                li.append(note);
            }
            li.addEventListener("mousedown", (e) => {
                e.preventDefault();
                commit(input, value);
            });
            list.append(li);
        }
        const at = items().findIndex((el) => el.getAttribute("aria-selected") === "true");
        active = -1;
        if (at >= 0) mark(at, false);
    };

    const open = (): void => {
        typed = false;
        render();
        reveal(pop, input, onKey);
        const base = parseTime(input.value);
        (list.querySelector<HTMLElement>('[aria-selected="true"]') ?? items().find((el) => (parseTime(el.dataset.value ?? "") ?? 0) >= (base ?? 480)))?.scrollIntoView({ block: "center" });
    };

    const onKey = (e: KeyboardEvent): void => {
        if (e.key === "ArrowDown" || e.key === "ArrowUp") {
            e.preventDefault();
            mark(active + (e.key === "ArrowDown" ? 1 : -1));
        } else if (e.key === "Enter" && items()[active] && !typed) {
            e.preventDefault();
            commit(input, items()[active].dataset.value ?? "");
        }
    };

    const settle = (): void => {
        const minutes = parseTime(input.value);
        input.value = minutes === null ? "" : hhmm(minutes);
    };
    input.addEventListener("focus", open);
    input.addEventListener("mousedown", () => shown || open());
    input.addEventListener("input", () => {
        typed = true;
        render();
    });
    input.addEventListener("change", settle, true);
    input.addEventListener("blur", settle);
};

const enhanceDate = (input: HTMLInputElement): void => {
    const { pop } = wrap(input, 10, "yyyy-mm-dd");
    const cal = document.createElement("div");
    cal.className = "pick-cal";
    pop.append(cal);
    let month = new Date();
    // Focus goes back to the field after a choice and must not open it again.
    let quiet = false;

    const choose = (value: string): void => {
        commit(input, value);
        quiet = true;
        input.focus();
        quiet = false;
    };

    const draw = (): void => {
        const today = iso(new Date());
        const chosen = input.value.trim();
        const turn = (by: number): void => {
            month = new Date(month.getFullYear(), month.getMonth() + by, 1);
            draw();
        };
        const head = document.createElement("div");
        head.className = "pick-head";
        const prev = button("icon-btn", "‹", () => turn(-1));
        const next = button("icon-btn", "›", () => turn(1));
        prev.setAttribute("aria-label", "Previous month");
        next.setAttribute("aria-label", "Next month");
        const title = document.createElement("span");
        title.textContent = monthOf.format(month);
        head.append(prev, title, next);

        const grid = document.createElement("div");
        grid.className = "pick-grid";
        for (const d of WEEKDAYS) {
            const c = document.createElement("span");
            c.className = "muted";
            c.textContent = d;
            grid.append(c);
        }
        const lead = (month.getDay() + 6) % 7;
        for (let i = 0; i < 42; i++) {
            const d = new Date(month.getFullYear(), month.getMonth(), 1 - lead + i);
            const b = button("pick-day", String(d.getDate()), () => choose(iso(d)));
            b.classList.toggle("outside", d.getMonth() !== month.getMonth());
            b.classList.toggle("today", iso(d) === today);
            b.setAttribute("aria-pressed", String(iso(d) === chosen));
            b.setAttribute("aria-label", iso(d));
            grid.append(b);
        }
        const foot = document.createElement("div");
        foot.className = "pick-foot";
        foot.append(button("btn btn-small", "Today", () => choose(today)));
        if (!input.required) foot.append(button("btn btn-small", "Clear", () => choose("")));
        cal.replaceChildren(head, grid, foot);
    };

    const open = (): void => {
        if (quiet) return;
        const base = parseDate(input.value) ?? new Date();
        month = new Date(base.getFullYear(), base.getMonth(), 1);
        draw();
        reveal(pop, input, (e) => {
            if (e.key !== "ArrowDown" || document.activeElement !== input) return;
            e.preventDefault();
            cal.querySelector<HTMLElement>('[aria-pressed="true"], .today, .pick-day')?.focus();
        });
    };
    input.addEventListener("focus", open);
    input.addEventListener("mousedown", () => shown || open());
};

export const startPicker = (): void => {
    enhance((root) => {
        all<HTMLInputElement>('input[type="time"]', root).forEach(enhanceTime);
        all<HTMLInputElement>('input[type="date"]', root).forEach(enhanceDate);
    });
    document.addEventListener(
        "keydown",
        (e) => {
            if (!shown) return;
            if (e.key === "Escape") {
                e.preventDefault();
                e.stopPropagation();
                const { input } = shown;
                hide();
                input.focus({ preventScroll: true });
                hide();
            } else shown.onKey(e);
        },
        true,
    );
    const outside = (e: Event): void => {
        if (shown && !shown.el.parentElement?.contains(e.target as Node)) hide();
    };
    document.addEventListener("pointerdown", outside);
    document.addEventListener("focusin", outside);
    // It cannot follow its field, so it closes when the dialog scrolls. The list
    // scrolls inside it and must not close itself.
    document.addEventListener("scroll", (e) => shown && !shown.el.contains(e.target as Node) && hide(), true);
};
