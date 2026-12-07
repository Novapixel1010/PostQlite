import { api, ApiError } from "./api.ts";
import { h, cls } from "./dom.ts";
import {
  PLATFORMS,
  charCount,
  formatCopyText,
  isValidTag,
  isoToLocalInput,
  localInputToIso,
  normalizeTag,
  platformInfo,
} from "./format.ts";
import type { Post, PostInput, Status } from "./types.ts";

export interface ComposerOptions {
  post?: Post;
  defaultPlatform: string;
  knownTags: string[];
  onSaved: (post: Post) => void;
}

const STATUS_OPTIONS: { id: Status; label: string }[] = [
  { id: "draft", label: "Draft" },
  { id: "scheduled", label: "Scheduled" },
  { id: "copied", label: "Copied" },
  { id: "archived", label: "Archived" },
];

let uid = 0;

export function openComposer(opts: ComposerOptions) {
  const editing = opts.post;
  const id = `composer-${++uid}`;
  let tags = [...(editing?.tags ?? [])];
  let saving = false;

  const titleInput = h("input", {
    id: `${id}-title`,
    type: "text",
    maxLength: 200,
    placeholder: "Optional internal title",
    value: editing?.title ?? "",
  });
  const platformSelect = h(
    "select",
    { id: `${id}-platform` },
    PLATFORMS.map((p) => h("option", { value: p.id }, p.label)),
  );
  platformSelect.value = editing?.platform ?? opts.defaultPlatform;

  const bodyInput = h("textarea", {
    id: `${id}-body`,
    rows: 8,
    placeholder: "What do you want to say?",
    value: editing?.body ?? "",
    required: true,
  });
  const counter = h("div", { class: "counter", "aria-live": "polite" });

  const tagList = h("div", { class: "tag-editor-chips" });
  const datalist = h("datalist", { id: `${id}-tags-list` }, opts.knownTags.map((t) => h("option", { value: t })));
  const tagInput = h("input", {
    id: `${id}-tags`,
    type: "text",
    placeholder: tags.length ? "Add tag…" : "Add tags: press Enter or comma",
    list: `${id}-tags-list`,
    autocomplete: "off",
  });
  const tagError = h("div", { class: "field-error", hidden: true });

  const scheduleInput = h("input", {
    id: `${id}-schedule`,
    type: "datetime-local",
    value: isoToLocalInput(editing?.scheduled_at ?? null),
  });
  const statusSelect = h(
    "select",
    { id: `${id}-status` },
    STATUS_OPTIONS.map((s) => h("option", { value: s.id }, s.label)),
  );
  statusSelect.value = editing?.status ?? "draft";

  const preview = h("pre", { class: "preview" });
  const formError = h("div", { class: "form-error", role: "alert", hidden: true });
  const saveBtn = h("button", { type: "submit", class: "btn btn-primary" }, editing ? "Save changes" : "Create post");

  const fieldErrors: Record<string, HTMLElement> = {};
  const errorSlot = (name: string) => (fieldErrors[name] = h("div", { class: "field-error", hidden: true }));

  function renderTags() {
    tagList.replaceChildren(
      ...tags.map((t) =>
        h(
          "span",
          { class: "chip chip-removable" },
          "#" + t,
          h(
            "button",
            {
              type: "button",
              class: "chip-x",
              "aria-label": `Remove tag ${t}`,
              onclick: () => {
                tags = tags.filter((x) => x !== t);
                renderTags();
                update();
                tagInput.focus();
              },
            },
            "×",
          ),
        ),
      ),
    );
    tagInput.placeholder = tags.length ? "Add tag…" : "Add tags: press Enter or comma";
  }

  function commitTagInput(): boolean {
    const parts = tagInput.value.split(/[\s,]+/).map(normalizeTag).filter(Boolean);
    tagError.hidden = true;
    for (const t of parts) {
      if (!isValidTag(t)) {
        tagError.textContent = `"${t}" can only contain letters, numbers and underscores.`;
        tagError.hidden = false;
        return false;
      }
    }
    for (const t of parts) if (!tags.includes(t)) tags.push(t);
    tagInput.value = "";
    renderTags();
    update();
    return true;
  }

  tagInput.addEventListener("keydown", (e) => {
    if (e.key === "Enter" || e.key === ",") {
      e.preventDefault();
      commitTagInput();
    } else if (e.key === "Backspace" && tagInput.value === "" && tags.length) {
      tags.pop();
      renderTags();
      update();
    }
  });
  tagInput.addEventListener("blur", () => {
    if (tagInput.value.trim()) commitTagInput();
  });
  // Selecting a datalist suggestion fires an input event without a key.
  tagInput.addEventListener("input", (e) => {
    if (!(e instanceof InputEvent) && opts.knownTags.includes(normalizeTag(tagInput.value))) commitTagInput();
  });

  function update() {
    const text = formatCopyText(bodyInput.value, tags);
    const n = charCount(text);
    const bodyN = charCount(bodyInput.value.trimEnd());
    const limit = platformInfo(platformSelect.value).limit;
    const over = limit !== null && n > limit;
    counter.className = cls("counter", over && "over", limit !== null && !over && n > limit * 0.9 && "near");
    counter.textContent =
      (limit !== null ? `${n} / ${limit}` : `${n} characters`) +
      (text.length !== bodyInput.value.trimEnd().length ? ` (body ${bodyN} + hashtags)` : "") +
      (over ? ` — ${n - limit!} over the ${platformInfo(platformSelect.value).label} limit` : "");
    preview.textContent = text || "Your post preview appears here.";
    preview.classList.toggle("muted", !text);
  }

  scheduleInput.addEventListener("change", () => {
    if (scheduleInput.value && statusSelect.value === "draft") statusSelect.value = "scheduled";
    if (!scheduleInput.value && statusSelect.value === "scheduled") statusSelect.value = "draft";
  });
  bodyInput.addEventListener("input", update);
  platformSelect.addEventListener("change", update);

  function showErrors(field: string | undefined, message: string) {
    for (const el of Object.values(fieldErrors)) el.hidden = true;
    formError.hidden = true;
    if (field && fieldErrors[field]) {
      fieldErrors[field].textContent = message;
      fieldErrors[field].hidden = false;
    } else {
      formError.textContent = message;
      formError.hidden = false;
    }
  }

  async function save(e: Event) {
    e.preventDefault();
    if (saving) return;
    if (tagInput.value.trim() && !commitTagInput()) return;
    if (!bodyInput.value.trim()) {
      showErrors("body", "Write something before saving.");
      bodyInput.focus();
      return;
    }
    const scheduledAt = localInputToIso(scheduleInput.value);
    if (scheduleInput.value && !scheduledAt) {
      showErrors("scheduled_at", "Enter a valid date and time.");
      return;
    }
    if (statusSelect.value === "scheduled" && !scheduledAt) {
      showErrors("scheduled_at", "Pick a date and time, or set the status to Draft.");
      return;
    }
    const input: PostInput = {
      title: titleInput.value.trim(),
      body: bodyInput.value,
      platform: platformSelect.value,
      tags,
      scheduled_at: scheduledAt,
      status: statusSelect.value as Status,
    };
    saving = true;
    saveBtn.disabled = true;
    saveBtn.textContent = "Saving…";
    try {
      const saved = editing ? await api.updatePost(editing.id, input) : await api.createPost(input);
      dialog.close();
      opts.onSaved(saved);
    } catch (err) {
      const apiErr = err instanceof ApiError ? err : null;
      showErrors(apiErr?.field, apiErr?.message ?? "Saving failed.");
    } finally {
      saving = false;
      saveBtn.disabled = false;
      saveBtn.textContent = editing ? "Save changes" : "Create post";
    }
  }

  const field = (label: string, forId: string, control: Node, ...extra: Node[]) =>
    h("div", { class: "field" }, h("label", { for: forId }, label), control, ...extra);

  const form = h(
    "form",
    { class: "composer", onsubmit: save, novalidate: true },
    h(
      "header",
      { class: "dialog-header" },
      h("h2", null, editing ? "Edit post" : "New post"),
      h("button", { type: "button", class: "icon-btn", "aria-label": "Close", onclick: () => dialog.close() }, "×"),
    ),
    h(
      "div",
      { class: "dialog-body" },
      h(
        "div",
        { class: "row" },
        field("Title", titleInput.id, titleInput, errorSlot("title")),
        field("Platform", platformSelect.id, platformSelect, errorSlot("platform")),
      ),
      field("Post", bodyInput.id, bodyInput, counter, errorSlot("body")),
      field(
        "Tags",
        tagInput.id,
        h("div", { class: "tag-editor", onclick: () => tagInput.focus() }, tagList, tagInput),
        datalist,
        tagError,
        errorSlot("tags"),
      ),
      h(
        "div",
        { class: "row" },
        field(
          "Scheduled for",
          scheduleInput.id,
          h(
            "div",
            { class: "inline" },
            scheduleInput,
            h(
              "button",
              {
                type: "button",
                class: "btn btn-ghost btn-sm",
                onclick: () => {
                  scheduleInput.value = "";
                  scheduleInput.dispatchEvent(new Event("change"));
                },
              },
              "Clear",
            ),
          ),
          errorSlot("scheduled_at"),
        ),
        field("Status", statusSelect.id, statusSelect, errorSlot("status")),
      ),
      h("div", { class: "field" }, h("span", { class: "label" }, "Copy preview"), preview),
      formError,
    ),
    h(
      "footer",
      { class: "dialog-footer" },
      h("span", { class: "hint" }, "Ctrl/⌘ + Enter to save"),
      h("button", { type: "button", class: "btn", onclick: () => dialog.close() }, "Cancel"),
      saveBtn,
    ),
  );

  form.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) save(e);
  });

  const dialog = h("dialog", { class: "dialog dialog-wide", "aria-labelledby": `${id}-heading` }, form);
  form.querySelector("h2")!.id = `${id}-heading`;
  dialog.addEventListener("close", () => dialog.remove());
  document.body.appendChild(dialog);
  renderTags();
  update();
  dialog.showModal();
  bodyInput.focus();
}
