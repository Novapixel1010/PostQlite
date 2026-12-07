export type Status = "draft" | "scheduled" | "copied" | "archived";

export interface Post {
  id: string;
  title: string;
  body: string;
  platform: string;
  tags: string[];
  scheduled_at: string | null;
  status: Status;
  copied_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface PostInput {
  title?: string;
  body?: string;
  platform?: string;
  tags?: string[];
  scheduled_at?: string | null;
  status?: Status;
}

export interface PostFilter {
  tag?: string;
  platform?: string;
  status?: string; // comma-separated
  from?: string;
  to?: string;
}

export interface TagCount {
  tag: string;
  count: number;
}

export interface Setting {
  key: string;
  value: string; // masked for secrets
  is_secret: boolean;
  is_configured: boolean;
  error?: string;
  updated_at: string;
}

export interface SettingWrite {
  key: string;
  value?: string;
  is_secret?: boolean;
  delete?: boolean;
}
