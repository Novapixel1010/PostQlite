import { h } from "./dom.ts";

/**
 * Writes text to the clipboard. Uses the async Clipboard API in secure
 * contexts and falls back to a hidden textarea + execCommand("copy"), which
 * also works over plain HTTP on a LAN. Must be called from a user gesture.
 */
export async function writeClipboard(text: string): Promise<boolean> {
  if (navigator.clipboard?.writeText && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // Permission denied or document not focused: try the fallback.
    }
  }
  return legacyCopy(text);
}

function legacyCopy(text: string): boolean {
  const ta = h("textarea", { value: text, readOnly: true, class: "clipboard-proxy", "aria-hidden": "true" });
  document.body.appendChild(ta);
  const prevFocus = document.activeElement as HTMLElement | null;
  ta.select();
  ta.setSelectionRange(0, text.length);
  let ok = false;
  try {
    ok = document.execCommand("copy");
  } catch {
    ok = false;
  }
  ta.remove();
  prevFocus?.focus?.();
  return ok;
}
