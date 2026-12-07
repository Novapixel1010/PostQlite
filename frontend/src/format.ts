// Pure helpers shared by the views (and unit-tested in format.test.ts).

export const PLATFORMS: { id: string; label: string; limit: number | null }[] = [
  { id: "x", label: "X", limit: 280 },
  { id: "linkedin", label: "LinkedIn", limit: 3000 },
  { id: "threads", label: "Threads", limit: 500 },
  { id: "bluesky", label: "Bluesky", limit: 300 },
  { id: "mastodon", label: "Mastodon", limit: 500 },
  { id: "instagram", label: "Instagram", limit: 2200 },
  { id: "facebook", label: "Facebook", limit: 63206 },
  { id: "tiktok", label: "TikTok", limit: 2200 },
  { id: "other", label: "Other", limit: null },
];

export function platformInfo(id: string) {
  return PLATFORMS.find((p) => p.id === id) ?? { id, label: id, limit: null };
}

/** Mirrors the server's tag normalization: "#GoLang " -> "golang". */
export function normalizeTag(raw: string): string {
  return raw.trim().replace(/^#+/, "").toLowerCase().replace(/\s+/g, "");
}

export function isValidTag(tag: string): boolean {
  return /^[\p{L}\p{N}_]{1,64}$/u.test(tag);
}

/**
 * Mirrors the server's copy formatting: body, blank line, then hashtags for
 * any tag not already present as a hashtag in the body.
 */
export function formatCopyText(body: string, tags: string[]): string {
  const trimmed = body.trimEnd();
  const present = new Set<string>();
  for (const m of trimmed.matchAll(/#([\p{L}\p{N}_]+)/gu)) present.add(m[1].toLowerCase());
  const hashtags = tags.filter((t) => !present.has(t)).map((t) => "#" + t);
  return hashtags.length ? `${trimmed}\n\n${hashtags.join(" ")}` : trimmed;
}

/** Counts user-perceived characters (grapheme clusters) where supported. */
export function charCount(text: string): number {
  const Seg = (Intl as unknown as { Segmenter?: typeof Intl.Segmenter }).Segmenter;
  if (Seg) {
    let n = 0;
    for (const _ of new Seg(undefined, { granularity: "grapheme" }).segment(text)) n++;
    return n;
  }
  return [...text].length;
}

const pad = (n: number) => String(n).padStart(2, "0");

/** ISO timestamp -> value for <input type="datetime-local"> in local time. */
export function isoToLocalInput(iso: string | null): string {
  if (!iso) return "";
  const d = new Date(iso);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** <input type="datetime-local"> value (local time) -> ISO timestamp. */
export function localInputToIso(value: string): string | null {
  if (!value) return null;
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? null : d.toISOString();
}

/** Local calendar date (YYYY-MM-DD) -> ISO bound for that local day. */
export function localDayBound(date: string, end: boolean): string | undefined {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date);
  if (!m) return undefined;
  const d = end
    ? new Date(+m[1], +m[2] - 1, +m[3], 23, 59, 59, 999)
    : new Date(+m[1], +m[2] - 1, +m[3], 0, 0, 0, 0);
  return d.toISOString();
}

export function localDayKey(iso: string): string {
  const d = new Date(iso);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

export function dayHeading(dayKey: string, now = new Date()): { label: string; relative: string | null; past: boolean } {
  const [y, m, d] = dayKey.split("-").map(Number);
  const day = new Date(y, m - 1, d);
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  const diff = Math.round((day.getTime() - today.getTime()) / 86_400_000);
  const label = day.toLocaleDateString(undefined, {
    weekday: "short",
    month: "short",
    day: "numeric",
    year: day.getFullYear() === today.getFullYear() ? undefined : "numeric",
  });
  const relative = diff === 0 ? "Today" : diff === 1 ? "Tomorrow" : diff === -1 ? "Yesterday" : null;
  return { label, relative, past: diff < 0 };
}

export function formatTime(iso: string): string {
  return new Date(iso).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
}

export function formatDateTime(iso: string): string {
  return new Date(iso).toLocaleString(undefined, {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}
