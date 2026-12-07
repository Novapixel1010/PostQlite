import type { Post, PostFilter, PostInput, Setting, SettingWrite, TagCount } from "./types.ts";

export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly code: string,
    readonly field?: string,
  ) {
    super(message);
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, {
      method,
      headers: body === undefined ? {} : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new ApiError("Can't reach the PostQlite server. Check that it is running.", 0, "network_error");
  }
  if (res.status === 204) return undefined as T;
  let data: unknown = null;
  try {
    data = await res.json();
  } catch {
    // Non-JSON response (proxy error page etc.)
  }
  if (!res.ok) {
    const err = (data as { error?: { message?: string; code?: string; field?: string } } | null)?.error;
    const fallback =
      res.status === 503 ? "The database is busy. Please try again." : `Request failed (${res.status})`;
    throw new ApiError(err?.message ?? fallback, res.status, err?.code ?? "http_error", err?.field);
  }
  return data as T;
}

export const api = {
  listPosts(filter: PostFilter): Promise<{ posts: Post[]; count: number }> {
    const q = new URLSearchParams();
    for (const [k, v] of Object.entries(filter)) if (v) q.set(k, v);
    const qs = q.toString();
    return request("GET", "/api/posts" + (qs ? "?" + qs : ""));
  },
  createPost: (input: PostInput) => request<Post>("POST", "/api/posts", input),
  updatePost: (id: string, patch: PostInput) => request<Post>("PATCH", `/api/posts/${encodeURIComponent(id)}`, patch),
  deletePost: (id: string) => request<void>("DELETE", `/api/posts/${encodeURIComponent(id)}`),
  copyPost: (id: string) =>
    request<{ text: string; post: Post }>("POST", `/api/posts/${encodeURIComponent(id)}/copy`),
  listTags: () => request<{ tags: TagCount[] }>("GET", "/api/tags"),
  listSettings: () => request<{ settings: Setting[] }>("GET", "/api/settings"),
  saveSettings: (settings: SettingWrite[]) => request<{ settings: Setting[] }>("PUT", "/api/settings", { settings }),
};
