import "./style.css";
import { api } from "./api.ts";
import { h, clear, cls } from "./dom.ts";
import { mountPlanner } from "./planner.ts";
import { DEFAULT_PLATFORM_KEY, mountSettings } from "./settings.ts";
import type { Setting } from "./types.ts";

let defaultPlatform = "other";
let openComposer: (() => void) | null = null;

function applySettings(settings: Setting[]) {
  defaultPlatform = settings.find((s) => s.key === DEFAULT_PLATFORM_KEY)?.value || "other";
}

const app = document.getElementById("app")!;
const nav = h("nav", { class: "nav", "aria-label": "Main" });
const newBtn = h(
  "button",
  {
    type: "button",
    class: "btn btn-primary",
    onclick: () => {
      if (openComposer) openComposer();
      else location.hash = "#/?compose=1";
    },
  },
  "+ New post",
);
const view = h("main", { class: "view" });

clear(
  app,
  h(
    "header",
    { class: "app-header" },
    h("a", { class: "brand", href: "#/" }, h("img", { src: "/favicon.svg", alt: "", width: 28, height: 28 }), h("span", null, "PostQlite")),
    nav,
    newBtn,
  ),
  view,
);

function route() {
  const path = location.hash.replace(/^#/, "").split("?")[0] || "/";
  const page = path.startsWith("/settings") ? "settings" : "planner";
  clear(
    nav,
    h("a", { href: "#/", class: cls(page === "planner" && "active"), "aria-current": page === "planner" ? "page" : undefined }, "Planner"),
    h("a", { href: "#/settings", class: cls(page === "settings" && "active"), "aria-current": page === "settings" ? "page" : undefined }, "Settings"),
  );
  openComposer = null;
  if (page === "settings") {
    document.title = "Settings · PostQlite";
    mountSettings(view, applySettings);
  } else {
    document.title = "PostQlite";
    const wantsCompose = new URLSearchParams(location.hash.split("?")[1] ?? "").has("compose");
    if (wantsCompose) history.replaceState(null, "", "#/");
    mountPlanner(view, {
      defaultPlatform: () => defaultPlatform,
      registerComposer: (fn) => (openComposer = fn),
    });
    if (wantsCompose) (openComposer as (() => void) | null)?.();
  }
}

// Only re-mount on real page changes; the planner rewrites its own query.
let currentPage = "";
window.addEventListener("hashchange", () => {
  const page = location.hash.startsWith("#/settings") ? "settings" : "planner";
  if (page !== currentPage || location.hash.includes("compose=1")) {
    currentPage = page;
    route();
  }
});
currentPage = location.hash.startsWith("#/settings") ? "settings" : "planner";
route();

api
  .listSettings()
  .then((r) => applySettings(r.settings))
  .catch(() => {
    /* non-fatal: composer falls back to "other" */
  });
