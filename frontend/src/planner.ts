import { api, ApiError } from "./api.ts";
import { writeClipboard } from "./clipboard.ts";
import { openComposer } from "./composer.ts";
import { h, clear, cls } from "./dom.ts";
import {
  PLATFORMS,
  dayHeading,
  formatCopyText,
  formatDateTime,
  formatTime,
  localDayBound,
  localDayKey,
  platformInfo,
} from "./format.ts";
import { toast } from "./toast.ts";
import type { Post, PostFilter, TagCount } from "./types.ts";

type View = "schedule" | "list";

interface PlannerState {
  view: View;
  tag: string;
  platform: string;
  status: string; // "active" | "all" | a status
  from: string; // local YYYY-MM-DD
  to: string;
}

const STATUS_FILTERS = [
  { id: "active", label: "Active (hide archived)" },
  { id: "all", label: "All statuses" },
  { id: "draft", label: "Drafts" },
  { id: "scheduled", label: "Scheduled" },
  { id: "copied", label: "Copied" },
  { id: "archived", label: "Archived" },
];

const DEFAULT_STATE: PlannerState = { view: "schedule", tag: "", platform: "", status: "active", from: "", to: "" };

export interface PlannerContext {
  defaultPlatform: () => string;
  /** Lets the app header's "New post" button reach the mounted planner. */
  registerComposer: (open: (() => void) | null) => void;
}

function stateFromHash(): PlannerState {
  const q = new URLSearchParams(location.hash.split("?")[1] ?? "");
  const s = { ...DEFAULT_STATE };
  for (const k of Object.keys(s) as (keyof PlannerState)[]) {
    const v = q.get(k);
    if (v !== null) (s as Record<string, string>)[k] = v;
  }
  if (s.view !== "list") s.view = "schedule";
  return s;
}

function stateToHash(s: PlannerState) {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(s)) {
    if (v && v !== (DEFAULT_STATE as unknown as Record<string, string>)[k]) q.set(k, v);
  }
  const qs = q.toString();
  const next = "#/" + (qs ? "?" + qs : "");
  if (location.hash !== next) history.replaceState(null, "", next);
}

function toApiFilter(s: PlannerState): PostFilter {
  return {
    tag: s.tag || undefined,
    platform: s.platform || undefined,
    status: s.status === "active" ? "draft,scheduled,copied" : s.status === "all" ? undefined : s.status,
    from: s.from ? localDayBound(s.from, false) : undefined,
    to: s.to ? localDayBound(s.to, true) : undefined,
  };
}

function hasFilters(s: PlannerState): boolean {
  return Boolean(s.tag || s.platform || s.from || s.to || s.status !== "active");
}

export function mountPlanner(root: HTMLElement, ctx: PlannerContext) {
  let state = stateFromHash();
  let posts: Post[] = [];
  let tags: TagCount[] = [];
  let loadSeq = 0;

  const toolbar = h("div", { class: "toolbar" });
  const sidebar = h("aside", { class: "sidebar" });
  const main = h("section", { class: "posts", "aria-live": "polite", "aria-busy": "true" });
  clear(root, h("div", { class: "planner" }, toolbar, h("div", { class: "planner-body" }, sidebar, main)));

  const compose = (post?: Post) =>
    openComposer({
      post,
      defaultPlatform: ctx.defaultPlatform(),
      knownTags: tags.map((t) => t.tag),
      onSaved: () => {
        toast(post ? "Post updated" : "Post created", "ok");
        load();
      },
    });
  ctx.registerComposer(() => compose());

  function setState(patch: Partial<PlannerState>) {
    state = { ...state, ...patch };
    stateToHash(state);
    renderToolbar();
    load();
  }

  function renderToolbar() {
    const select = (label: string, value: string, options: { id: string; label: string }[], key: keyof PlannerState) => {
      const el = h(
        "select",
        { "aria-label": label, onchange: (e: Event) => setState({ [key]: (e.target as HTMLSelectElement).value }) },
        options.map((o) => h("option", { value: o.id }, o.label)),
      );
      el.value = value;
      return el;
    };
    const tagOptions = [{ id: "", label: "All tags" }, ...tags.map((t) => ({ id: t.tag, label: `#${t.tag} (${t.count})` }))];
    if (state.tag && !tags.some((t) => t.tag === state.tag)) tagOptions.push({ id: state.tag, label: "#" + state.tag });

    const dateInput = (label: string, key: "from" | "to") =>
      h(
        "label",
        { class: "date-filter" },
        h("span", null, label),
        h("input", {
          type: "date",
          value: state[key],
          onchange: (e: Event) => setState({ [key]: (e.target as HTMLInputElement).value }),
        }),
      );

    clear(
      toolbar,
      h(
        "div",
        { class: "segmented", role: "group", "aria-label": "View" },
        (["schedule", "list"] as View[]).map((v) =>
          h(
            "button",
            {
              type: "button",
              class: cls(state.view === v && "active"),
              "aria-pressed": String(state.view === v),
              onclick: () => setState({ view: v }),
            },
            v === "schedule" ? "Schedule" : "List",
          ),
        ),
      ),
      h(
        "div",
        { class: "filters" },
        select("Platform", state.platform, [{ id: "", label: "All platforms" }, ...PLATFORMS], "platform"),
        select("Status", state.status, STATUS_FILTERS, "status"),
        select("Tag", state.tag, tagOptions, "tag"),
        dateInput("From", "from"),
        dateInput("To", "to"),
        hasFilters(state) &&
          h(
            "button",
            { type: "button", class: "btn btn-ghost btn-sm", onclick: () => setState({ ...DEFAULT_STATE, view: state.view }) },
            "Clear filters",
          ),
      ),
    );
  }

  function renderSidebar() {
    const counts = { draft: 0, scheduled: 0, copied: 0, overdue: 0 };
    const now = Date.now();
    for (const p of posts) {
      if (p.status in counts) counts[p.status as keyof typeof counts]++;
      if (p.status === "scheduled" && p.scheduled_at && Date.parse(p.scheduled_at) < now) counts.overdue++;
    }
    clear(
      sidebar,
      h(
        "div",
        { class: "panel" },
        h("h3", null, "In view"),
        h(
          "dl",
          { class: "stats" },
          h("div", null, h("dt", null, "Scheduled"), h("dd", null, counts.scheduled)),
          h("div", null, h("dt", null, "Drafts"), h("dd", null, counts.draft)),
          h("div", null, h("dt", null, "Copied"), h("dd", null, counts.copied)),
          counts.overdue > 0 && h("div", { class: "overdue" }, h("dt", null, "Overdue"), h("dd", null, counts.overdue)),
        ),
      ),
      h(
        "div",
        { class: "panel" },
        h("h3", null, "Tags"),
        tags.length === 0
          ? h("p", { class: "muted small" }, "No tags yet. Add tags in the composer to group posts.")
          : h(
              "div",
              { class: "tag-cloud" },
              tags.map((t) =>
                h(
                  "button",
                  {
                    type: "button",
                    class: cls("chip", state.tag === t.tag && "chip-active"),
                    "aria-pressed": String(state.tag === t.tag),
                    onclick: () => setState({ tag: state.tag === t.tag ? "" : t.tag }),
                  },
                  "#" + t.tag,
                  h("span", { class: "chip-count" }, t.count),
                ),
              ),
            ),
      ),
    );
  }

  async function copyPost(post: Post, btn: HTMLButtonElement) {
    // Copy synchronously within the click gesture using the locally
    // formatted text, then record the copy on the server.
    const text = formatCopyText(post.body, post.tags);
    const ok = await writeClipboard(text);
    if (!ok) {
      openManualCopy(text, post);
      return;
    }
    flash(btn, "Copied ✓");
    try {
      const res = await api.copyPost(post.id);
      if (res.text !== text) await writeClipboard(res.text);
      toast("Copied to clipboard — paste it into " + platformInfo(post.platform).label, "ok");
      load();
    } catch (err) {
      toast(`Copied, but the status could not be updated: ${(err as Error).message}`, "error");
    }
  }

  function openManualCopy(text: string, post: Post) {
    const ta = h("textarea", { value: text, readOnly: true, rows: 8, class: "manual-copy" });
    const dialog = h(
      "dialog",
      { class: "dialog" },
      h(
        "div",
        { class: "dialog-header" },
        h("h2", null, "Copy manually"),
        h("button", { type: "button", class: "icon-btn", "aria-label": "Close", onclick: () => dialog.close() }, "×"),
      ),
      h(
        "div",
        { class: "dialog-body" },
        h("p", { class: "muted" }, "Your browser blocked clipboard access. The text is selected — press Ctrl/⌘ + C."),
        ta,
      ),
      h(
        "div",
        { class: "dialog-footer" },
        h("button", { type: "button", class: "btn", onclick: () => dialog.close() }, "Close"),
        h(
          "button",
          {
            type: "button",
            class: "btn btn-primary",
            onclick: async () => {
              try {
                await api.copyPost(post.id);
                dialog.close();
                toast("Marked as copied", "ok");
                load();
              } catch (err) {
                toast((err as Error).message, "error");
              }
            },
          },
          "Mark as copied",
        ),
      ),
    );
    dialog.addEventListener("close", () => dialog.remove());
    document.body.appendChild(dialog);
    dialog.showModal();
    ta.focus();
    ta.select();
  }

  async function mutate(action: () => Promise<unknown>, success: string) {
    try {
      await action();
      toast(success, "ok");
      load();
    } catch (err) {
      toast(err instanceof ApiError ? err.message : "Something went wrong", "error");
    }
  }

  function card(p: Post, showDate: boolean): HTMLElement {
    const overdue = p.status === "scheduled" && p.scheduled_at !== null && Date.parse(p.scheduled_at) < Date.now();
    const platform = platformInfo(p.platform);
    const copyBtn = h(
      "button",
      { type: "button", class: "btn btn-primary btn-sm", onclick: (e: Event) => copyPost(p, e.currentTarget as HTMLButtonElement) },
      "Copy",
    );
    return h(
      "article",
      { class: cls("card", `status-${p.status}`, overdue && "is-overdue") },
      h(
        "div",
        { class: "card-when" },
        p.scheduled_at
          ? h("time", { dateTime: p.scheduled_at, title: new Date(p.scheduled_at).toLocaleString() }, showDate ? formatDateTime(p.scheduled_at) : formatTime(p.scheduled_at))
          : h("span", { class: "muted" }, "No date"),
      ),
      h(
        "div",
        { class: "card-main" },
        h(
          "div",
          { class: "card-meta" },
          h("span", { class: `badge platform platform-${platform.id}` }, platform.label),
          h("span", { class: `pill pill-${p.status}` }, p.status),
          overdue && h("span", { class: "pill pill-overdue" }, "overdue"),
          p.copied_at && h("span", { class: "muted small" }, "copied " + formatDateTime(p.copied_at)),
        ),
        p.title && h("h4", { class: "card-title" }, p.title),
        h("p", { class: "card-body" }, p.body),
        p.tags.length > 0 &&
          h(
            "div",
            { class: "card-tags" },
            p.tags.map((t) =>
              h("button", { type: "button", class: "chip chip-sm", onclick: () => setState({ tag: t }), title: `Filter by #${t}` }, "#" + t),
            ),
          ),
      ),
      h(
        "div",
        { class: "card-actions" },
        copyBtn,
        h("button", { type: "button", class: "btn btn-sm", onclick: () => compose(p) }, "Edit"),
        p.status === "archived"
          ? h(
              "button",
              {
                type: "button",
                class: "btn btn-ghost btn-sm",
                onclick: () => mutate(() => api.updatePost(p.id, { status: p.scheduled_at ? "scheduled" : "draft" }), "Post restored"),
              },
              "Restore",
            )
          : h(
              "button",
              {
                type: "button",
                class: "btn btn-ghost btn-sm",
                onclick: () => mutate(() => api.updatePost(p.id, { status: "archived" }), "Post archived"),
              },
              "Archive",
            ),
        h(
          "button",
          {
            type: "button",
            class: "btn btn-ghost btn-sm btn-danger",
            onclick: () => {
              if (confirm(`Delete "${p.title || p.body.slice(0, 40)}"? This cannot be undone.`)) {
                mutate(() => api.deletePost(p.id), "Post deleted");
              }
            },
          },
          "Delete",
        ),
      ),
    );
  }

  function renderPosts() {
    main.setAttribute("aria-busy", "false");
    if (posts.length === 0) {
      clear(
        main,
        hasFilters(state)
          ? h(
              "div",
              { class: "empty" },
              h("h3", null, "No posts match these filters"),
              h("p", { class: "muted" }, "Try a different tag, platform, status or date range."),
              h("button", { type: "button", class: "btn", onclick: () => setState({ ...DEFAULT_STATE, view: state.view }) }, "Clear filters"),
            )
          : h(
              "div",
              { class: "empty" },
              h("h3", null, "Your queue is empty"),
              h("p", { class: "muted" }, "Draft a post, tag it, pick a platform and a time. When it's time, copy it with one click."),
              h("button", { type: "button", class: "btn btn-primary", onclick: () => compose() }, "Create your first post"),
            ),
      );
      return;
    }
    if (state.view === "list") {
      clear(main, h("div", { class: "group" }, posts.map((p) => card(p, true))));
      return;
    }
    const groups = new Map<string, Post[]>();
    const unscheduled: Post[] = [];
    for (const p of posts) {
      if (!p.scheduled_at) {
        unscheduled.push(p);
        continue;
      }
      const key = localDayKey(p.scheduled_at);
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key)!.push(p);
    }
    const sections: HTMLElement[] = [];
    for (const [key, list] of groups) {
      const d = dayHeading(key);
      sections.push(
        h(
          "section",
          { class: cls("group", d.past && "group-past"), "aria-label": d.label },
          h(
            "h3",
            { class: "group-heading" },
            d.relative && h("span", { class: "relative" }, d.relative),
            d.label,
            h("span", { class: "group-count" }, list.length),
          ),
          list.map((p) => card(p, false)),
        ),
      );
    }
    if (unscheduled.length) {
      sections.push(
        h(
          "section",
          { class: "group", "aria-label": "Unscheduled" },
          h("h3", { class: "group-heading" }, "Unscheduled", h("span", { class: "group-count" }, unscheduled.length)),
          unscheduled.map((p) => card(p, false)),
        ),
      );
    }
    clear(main, sections);
  }

  async function load() {
    const seq = ++loadSeq;
    main.setAttribute("aria-busy", "true");
    if (!posts.length) clear(main, h("div", { class: "loading" }, h("span", { class: "spinner" }), "Loading posts…"));
    else main.classList.add("refreshing");
    try {
      const [postRes, tagRes] = await Promise.all([api.listPosts(toApiFilter(state)), api.listTags()]);
      if (seq !== loadSeq) return; // a newer load superseded this one
      posts = postRes.posts;
      tags = tagRes.tags;
      renderToolbar();
      renderSidebar();
      renderPosts();
    } catch (err) {
      if (seq !== loadSeq) return;
      main.setAttribute("aria-busy", "false");
      clear(
        main,
        h(
          "div",
          { class: "empty error" },
          h("h3", null, "Couldn't load posts"),
          h("p", { class: "muted" }, (err as Error).message),
          h("button", { type: "button", class: "btn", onclick: () => load() }, "Retry"),
        ),
      );
    } finally {
      if (seq === loadSeq) main.classList.remove("refreshing");
    }
  }

  renderToolbar();
  renderSidebar();
  load();
}

function flash(btn: HTMLButtonElement, label: string) {
  const original = btn.textContent;
  btn.textContent = label;
  btn.classList.add("flash");
  setTimeout(() => {
    btn.textContent = original;
    btn.classList.remove("flash");
  }, 1500);
}
