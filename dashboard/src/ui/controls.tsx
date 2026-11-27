import { useEffect, useId, useRef, useState, type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode, type TextareaHTMLAttributes } from "react";
import "./controls.css";

// The form controls every page uses. None is the browser's own: native
// selects and checkboxes don't match the rest of the console.

type ButtonKind = "primary" | "quiet" | "danger";

export function Button({ kind = "quiet", className = "", ...rest }: ButtonHTMLAttributes<HTMLButtonElement> & { kind?: ButtonKind }) {
    return <button type="button" className={`btn btn-${kind} ${className}`} {...rest} />;
}

export function Input({ className = "", ...rest }: InputHTMLAttributes<HTMLInputElement>) {
    return <input className={`input ${className}`} {...rest} />;
}

export function TextArea({ className = "", ...rest }: TextareaHTMLAttributes<HTMLTextAreaElement>) {
    return <textarea className={`input textarea ${className}`} spellCheck={false} {...rest} />;
}

export function Field({ label, hint, children }: { label: string; hint?: ReactNode; children: ReactNode }) {
    return (
        <label className="field">
            <span className="field-label">{label}</span>
            {children}
            {hint && <span className="field-hint">{hint}</span>}
        </label>
    );
}

export function Switch({ on, onChange, disabled, label }: { on: boolean; onChange: (on: boolean) => void; disabled?: boolean; label: string }) {
    return (
        <button
            type="button"
            role="switch"
            aria-checked={on}
            aria-label={label}
            disabled={disabled}
            className={`switch ${on ? "switch-on" : ""}`}
            onClick={() => onChange(!on)}
        >
            <span className="switch-knob" />
        </button>
    );
}

export interface Option<T extends string> {
    value: T;
    label: string;
}

/** Select is a button that opens a listbox: arrows move, Enter picks, Escape closes. */
export function Select<T extends string>({ value, options, onChange, label }: { value: T; options: Option<T>[]; onChange: (v: T) => void; label: string }) {
    const [open, setOpen] = useState(false);
    const [active, setActive] = useState(0);
    const root = useRef<HTMLDivElement>(null);
    const id = useId();
    const current = options.find((o) => o.value === value);

    useEffect(() => {
        if (!open) return;
        const close = (e: MouseEvent) => root.current?.contains(e.target as Node) || setOpen(false);
        addEventListener("mousedown", close);
        return () => removeEventListener("mousedown", close);
    }, [open]);

    const pick = (i: number) => {
        onChange(options[i].value);
        setOpen(false);
    };
    const onKey = (e: React.KeyboardEvent) => {
        if (!open && (e.key === "ArrowDown" || e.key === "Enter" || e.key === " ")) {
            e.preventDefault();
            setActive(Math.max(0, options.findIndex((o) => o.value === value)));
            setOpen(true);
        } else if (open && e.key === "ArrowDown") {
            e.preventDefault();
            setActive((a) => Math.min(a + 1, options.length - 1));
        } else if (open && e.key === "ArrowUp") {
            e.preventDefault();
            setActive((a) => Math.max(a - 1, 0));
        } else if (open && e.key === "Enter") {
            e.preventDefault();
            pick(active);
        } else if (e.key === "Escape") {
            setOpen(false);
        }
    };

    return (
        <div className="select" ref={root}>
            <button
                type="button"
                className="input select-button"
                aria-haspopup="listbox"
                aria-expanded={open}
                aria-controls={id}
                aria-label={label}
                onClick={() => setOpen((o) => !o)}
                onKeyDown={onKey}
            >
                <span>{current?.label ?? value}</span>
                <span className="select-caret" aria-hidden>
                    ▾
                </span>
            </button>
            {open && (
                <ul className="select-list" role="listbox" id={id}>
                    {options.map((o, i) => (
                        <li
                            key={o.value}
                            role="option"
                            aria-selected={o.value === value}
                            className={`select-option ${i === active ? "select-active" : ""}`}
                            onMouseEnter={() => setActive(i)}
                            onMouseDown={(e) => {
                                e.preventDefault();
                                pick(i);
                            }}
                        >
                            {o.label}
                        </li>
                    ))}
                </ul>
            )}
        </div>
    );
}
