import { h } from "./dom.ts";

let region: HTMLElement | null = null;

export function toast(message: string, kind: "ok" | "error" | "info" = "info") {
  if (!region) {
    region = h("div", { class: "toasts", role: "status", "aria-live": "polite" });
    document.body.appendChild(region);
  }
  const el = h("div", { class: `toast toast-${kind}` }, message);
  region.appendChild(el);
  setTimeout(() => {
    el.classList.add("leaving");
    setTimeout(() => el.remove(), 300);
  }, kind === "error" ? 6000 : 3000);
}
