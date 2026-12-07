import { api, ApiError } from "./api.ts";
import { h, clear, cls } from "./dom.ts";
import { PLATFORMS, formatDateTime } from "./format.ts";
import { toast } from "./toast.ts";
import type { Setting, SettingWrite } from "./types.ts";

interface FieldDef {
  key: string;
  label: string;
  secret: boolean;
  placeholder?: string;
  options?: { id: string; label: string }[];
}

interface SectionDef {
  id: string;
  title: string;
  description: string;
  fields: FieldDef[];
}

export const DEFAULT_PLATFORM_KEY = "general.default_platform";

const SECTIONS: SectionDef[] = [
  {
    id: "general",
    title: "General",
    description: "Defaults for the composer.",
    fields: [{ key: DEFAULT_PLATFORM_KEY, label: "Default platform", secret: false, options: PLATFORMS }],
  },
  {
    id: "x",
    title: "X (Twitter)",
    description: "OAuth 1.0a user-context credentials from the X developer portal.",
    fields: [
      { key: "x.api_key", label: "API key", secret: true },
      { key: "x.api_secret", label: "API key secret", secret: true },
      { key: "x.access_token", label: "Access token", secret: true },
      { key: "x.access_token_secret", label: "Access token secret", secret: true },
    ],
  },
  {
    id: "linkedin",
    title: "LinkedIn",
    description: "App credentials and a member access token.",
    fields: [
      { key: "linkedin.client_id", label: "Client ID", secret: false },
      { key: "linkedin.client_secret", label: "Client secret", secret: true },
      { key: "linkedin.access_token", label: "Access token", secret: true },
    ],
  },
  {
    id: "bluesky",
    title: "Bluesky",
    description: "Use an app password, never your main account password.",
    fields: [
      { key: "bluesky.handle", label: "Handle", secret: false, placeholder: "you.bsky.social" },
      { key: "bluesky.app_password", label: "App password", secret: true },
    ],
  },
  {
    id: "threads",
    title: "Threads",
    description: "Threads API user ID and long-lived access token.",
    fields: [
      { key: "threads.user_id", label: "User ID", secret: false },
      { key: "threads.access_token", label: "Access token", secret: true },
    ],
  },
  {
    id: "mastodon",
    title: "Mastodon",
    description: "Your instance and an application access token.",
    fields: [
      { key: "mastodon.instance_url", label: "Instance URL", secret: false, placeholder: "https://mastodon.social" },
      { key: "mastodon.access_token", label: "Access token", secret: true },
    ],
  },
];

const KNOWN_KEYS = new Set(SECTIONS.flatMap((s) => s.fields.map((f) => f.key)));

export function mountSettings(root: HTMLElement, onChange: (settings: Setting[]) => void) {
  let settings: Setting[] = [];
  const container = h("div", { class: "settings" });
  clear(root, container);

  const byKey = () => new Map(settings.map((s) => [s.key, s]));

  async function save(writes: SettingWrite[], btn: HTMLButtonElement, success: string): Promise<boolean> {
    btn.disabled = true;
    const label = btn.textContent;
    btn.textContent = "Saving…";
    try {
      settings = (await api.saveSettings(writes)).settings;
      onChange(settings);
      toast(success, "ok");
      render();
      return true;
    } catch (err) {
      toast(err instanceof ApiError ? err.message : "Saving failed", "error");
      btn.disabled = false;
      btn.textContent = label;
      return false;
    }
  }

  function statusFor(s: Setting | undefined) {
    if (!s || !s.is_configured) return h("span", { class: "pill pill-muted" }, "Not set");
    if (s.error) return h("span", { class: "pill pill-overdue", title: s.error }, "Unreadable");
    return h(
      "span",
      { class: "pill pill-ok", title: "Updated " + formatDateTime(s.updated_at) },
      s.is_secret ? h("span", { class: "mono" }, s.value) : "Set",
    );
  }

  function sectionCard(section: SectionDef, current: Map<string, Setting>) {
    const inputs = new Map<string, HTMLInputElement | HTMLSelectElement>();
    const saveBtn = h("button", { type: "submit", class: "btn btn-primary btn-sm", disabled: true }, "Save");
    const markDirty = () => {
      saveBtn.disabled = ![...inputs].some(([key, el]) => isDirty(key, el));
    };
    const isDirty = (key: string, el: HTMLInputElement | HTMLSelectElement) => {
      const def = section.fields.find((f) => f.key === key)!;
      return def.secret ? el.value.trim() !== "" : el.value !== (current.get(key)?.value ?? "");
    };

    const rows = section.fields.map((f) => {
      const s = current.get(f.key);
      const id = "setting-" + f.key.replace(/\./g, "-");
      let control: HTMLInputElement | HTMLSelectElement;
      if (f.options) {
        control = h("select", { id, onchange: markDirty }, h("option", { value: "" }, "—"), f.options.map((o) => h("option", { value: o.id }, o.label)));
        control.value = s?.value ?? "";
      } else {
        control = h("input", {
          id,
          type: f.secret ? "password" : "text",
          autocomplete: f.secret ? "new-password" : "off",
          spellcheck: false,
          placeholder: f.secret ? (s?.is_configured ? "Enter a new value to replace" : "Paste key") : (f.placeholder ?? ""),
          value: f.secret ? "" : (s?.value ?? ""),
          oninput: markDirty,
        });
      }
      inputs.set(f.key, control);
      const reveal =
        f.secret &&
        h(
          "button",
          {
            type: "button",
            class: "btn btn-ghost btn-sm",
            "aria-label": `Show ${f.label} while typing`,
            onclick: (e: Event) => {
              const input = control as HTMLInputElement;
              input.type = input.type === "password" ? "text" : "password";
              (e.currentTarget as HTMLButtonElement).textContent = input.type === "password" ? "Show" : "Hide";
            },
          },
          "Show",
        );
      const remove =
        s &&
        h(
          "button",
          {
            type: "button",
            class: "btn btn-ghost btn-sm btn-danger",
            onclick: (e: Event) => {
              if (confirm(`Remove ${section.title} ${f.label}?`)) {
                save([{ key: f.key, delete: true }], e.currentTarget as HTMLButtonElement, `${f.label} removed`);
              }
            },
          },
          "Remove",
        );
      return h(
        "div",
        { class: "setting-row" },
        h("label", { for: id }, f.label, f.secret && h("span", { class: "lock", title: "Encrypted at rest" }, "🔒")),
        h("div", { class: "setting-status" }, statusFor(s)),
        h("div", { class: "inline" }, control, reveal, remove),
      );
    });

    const configured = section.fields.filter((f) => current.get(f.key)?.is_configured).length;
    return h(
      "form",
      {
        class: "panel setting-card",
        onsubmit: (e: Event) => {
          e.preventDefault();
          const writes: SettingWrite[] = [];
          for (const [key, el] of inputs) {
            if (!isDirty(key, el)) continue;
            const def = section.fields.find((f) => f.key === key)!;
            if (!def.secret && el.value === "") writes.push({ key, delete: true });
            else writes.push({ key, value: def.secret ? el.value.trim() : el.value, is_secret: def.secret });
          }
          if (writes.length) save(writes, saveBtn, `${section.title} settings saved`);
        },
      },
      h(
        "header",
        { class: "setting-card-header" },
        h("div", null, h("h3", null, section.title), h("p", { class: "muted small" }, section.description)),
        section.id !== "general" &&
          h("span", { class: cls("pill", configured ? "pill-ok" : "pill-muted") }, `${configured}/${section.fields.length} set`),
      ),
      rows,
      h("footer", { class: "setting-card-footer" }, saveBtn),
    );
  }

  function customCard(current: Map<string, Setting>) {
    const custom = [...current.values()].filter((s) => !KNOWN_KEYS.has(s.key));
    const keyInput = h("input", { type: "text", placeholder: "e.g. webhook.url", "aria-label": "Key", spellcheck: false, pattern: "[a-z0-9][a-z0-9_.\\-]*" });
    const valueInput = h("input", { type: "password", placeholder: "Value", "aria-label": "Value", autocomplete: "new-password" });
    const secretBox = h("input", {
      type: "checkbox",
      checked: true,
      onchange: () => (valueInput.type = secretBox.checked ? "password" : "text"),
    });
    const addBtn = h("button", { type: "submit", class: "btn btn-sm" }, "Add");
    return h(
      "div",
      { class: "panel setting-card" },
      h(
        "header",
        { class: "setting-card-header" },
        h("div", null, h("h3", null, "Custom settings"), h("p", { class: "muted small" }, "Any other key/value your setup needs. Keys use lowercase letters, digits, '.', '_' and '-'.")),
      ),
      custom.length === 0
        ? h("p", { class: "muted small" }, "No custom settings.")
        : custom.map((s) =>
            h(
              "div",
              { class: "setting-row" },
              h("span", { class: "mono" }, s.key, s.is_secret && h("span", { class: "lock", title: "Encrypted at rest" }, "🔒")),
              h("div", { class: "setting-status" }, s.is_secret ? statusFor(s) : h("span", { class: "mono small" }, s.value)),
              h(
                "div",
                { class: "inline" },
                h(
                  "button",
                  {
                    type: "button",
                    class: "btn btn-ghost btn-sm btn-danger",
                    onclick: (e: Event) => {
                      if (confirm(`Remove ${s.key}?`)) save([{ key: s.key, delete: true }], e.currentTarget as HTMLButtonElement, `${s.key} removed`);
                    },
                  },
                  "Remove",
                ),
              ),
            ),
          ),
      h(
        "form",
        {
          class: "custom-add",
          onsubmit: (e: Event) => {
            e.preventDefault();
            const key = keyInput.value.trim().toLowerCase();
            if (!key) return keyInput.focus();
            save([{ key, value: valueInput.value, is_secret: secretBox.checked }], addBtn, `${key} saved`);
          },
        },
        keyInput,
        valueInput,
        h("label", { class: "checkbox" }, secretBox, "Secret"),
        addBtn,
      ),
    );
  }

  function render() {
    const current = byKey();
    const anySecret = settings.some((s) => s.is_secret && s.is_configured);
    clear(
      container,
      h(
        "div",
        { class: "page-header" },
        h("h2", null, "Admin settings"),
        h(
          "p",
          { class: "muted" },
          "Credentials for future publishing integrations. Secrets are encrypted at rest with AES-256-GCM using the master key in ",
          h("code", null, "/data/master.key"),
          ". Saved values are never sent back to the browser — only a masked hint.",
        ),
      ),
      !anySecret &&
        h(
          "div",
          { class: "empty-banner" },
          h("strong", null, "No API keys saved yet. "),
          "PostQlite works fine without them: posts are copied to your clipboard for manual posting. Keys you add here are stored for upcoming auto-publishing.",
        ),
      h("div", { class: "settings-grid" }, SECTIONS.map((s) => sectionCard(s, current)), customCard(current)),
    );
  }

  async function load() {
    clear(container, h("div", { class: "loading" }, h("span", { class: "spinner" }), "Loading settings…"));
    try {
      settings = (await api.listSettings()).settings;
      render();
    } catch (err) {
      clear(
        container,
        h(
          "div",
          { class: "empty error" },
          h("h3", null, "Couldn't load settings"),
          h("p", { class: "muted" }, (err as Error).message),
          h("button", { type: "button", class: "btn", onclick: load }, "Retry"),
        ),
      );
    }
  }

  load();
}
