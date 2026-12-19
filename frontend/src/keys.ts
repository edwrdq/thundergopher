import { useEffect, useRef } from "react";

export type Action =
  | "down" | "up" | "first" | "last" | "open"
  | "search" | "halfDown" | "halfUp" | "loadRemote" | "help" | "close"
  | "nextAccount" | "prevAccount" | "settings" | "compose" | "reply";

export type Bind = { keys: string; action: Action; desc: string };

// The one key -> action table. A sequence is keys separated by spaces ("g g");
// ctrl is written "C-x". Several binds may share an action. Loading this from a
// user config later only means replacing this array.
export const keymap: Bind[] = [
  { keys: "j", action: "down", desc: "next email" },
  { keys: "k", action: "up", desc: "previous email" },
  { keys: "g g", action: "first", desc: "first email" },
  { keys: "G", action: "last", desc: "last email" },
  { keys: "Enter", action: "open", desc: "open email" },
  { keys: "o", action: "open", desc: "open email" },
  { keys: "/", action: "search", desc: "search" },
  { keys: "C-d", action: "halfDown", desc: "scroll message down (plain text only)" },
  { keys: "C-u", action: "halfUp", desc: "scroll message up (plain text only)" },
  { keys: "i", action: "loadRemote", desc: "load remote content in this email" },
  { keys: "g t", action: "nextAccount", desc: "next account (g then t)" },
  { keys: "g T", action: "prevAccount", desc: "previous account (g then shift-t)" },
  { keys: "g s", action: "settings", desc: "toggle settings (accounts)" },
  { keys: "c", action: "compose", desc: "compose a new message" },
  { keys: "r", action: "reply", desc: "reply to the open email (only fills compose; nothing is sent)" },
  { keys: "?", action: "help", desc: "toggle this help" },
  { keys: "Escape", action: "close", desc: "leave a field; close help, settings or compose (asks before discarding a draft)" },
];

// "g g" -> "gg", "C-d" -> "ctrl-d", for display.
export function formatKeys(keys: string) {
  return keys.split(" ").map((k) => k.replace(/^C-/, "ctrl-")).join("");
}

function keyName(e: KeyboardEvent): string | null {
  if (e.altKey || e.metaKey) return null;
  if (["Shift", "Control", "Alt", "Meta"].includes(e.key)) return null;
  return e.ctrlKey ? `C-${e.key.toLowerCase()}` : e.key;
}

export function isTyping(el: Element | null) {
  return el instanceof HTMLElement &&
    (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName));
}

// Runs normal-mode binds. Ignores keys while an input is focused (insert mode).
export function useKeybinds(handlers: Record<Action, () => void>) {
  const latest = useRef(handlers);
  latest.current = handlers;

  useEffect(() => {
    let pending: string[] = [];
    let timer: number | undefined;

    const onKey = (e: KeyboardEvent) => {
      if (isTyping(document.activeElement)) return;
      const k = keyName(e);
      if (!k) return;
      clearTimeout(timer);

      // Try the pending sequence plus this key; if that matches nothing,
      // drop the pending keys and try this key on its own.
      for (const seq of pending.length ? [[...pending, k], [k]] : [[k]]) {
        const s = seq.join(" ");
        const bind = keymap.find((b) => b.keys === s);
        if (bind) {
          e.preventDefault();
          pending = [];
          latest.current[bind.action]();
          return;
        }
        if (keymap.some((b) => b.keys.startsWith(s + " "))) {
          e.preventDefault();
          pending = seq;
          timer = window.setTimeout(() => { pending = []; }, 1000);
          return;
        }
      }
      pending = [];
    };

    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("keydown", onKey);
      clearTimeout(timer);
    };
  }, []);
}
