// Typed calls to the Go API. Every call goes to /api on this site, which
// Next.js passes on to the API, so the session cookie is first-party.

export type Option = { ID: string; Label: string };

export type Options = {
  types: Option[];
  fields: Option[];
  locations: Option[];
  bot_username: string;
  dev_login: boolean;
};

export type Me = {
  telegram_id: number;
  consented: boolean;
  signed_up: boolean;
  digest_hour: number;
  timezone: string;
  paused: boolean;
  bot_blocked: boolean;
  types: string[];
  field: string;
  location: string;
};

export type Channel = {
  id: number;
  title: string;
  username: string;
  link: string;
  following: boolean;
  matches: number;
};

export type Item = {
  id: number;
  type: string;
  type_label: string;
  title: string;
  organization: string;
  location: string;
  deadline: string | null;
  deadline_text: string;
  urgent: boolean;
  link: string;
};

export type Today = {
  date: string;
  items: Item[];
  more: number;
  signed_up: boolean;
  paused: boolean;
};

export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(`/api${path}`, {
    method,
    credentials: "same-origin",
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
    cache: "no-store",
  });
  if (res.status === 204) return undefined as T;
  let data: unknown = null;
  try {
    data = await res.json();
  } catch {
    // An empty or non-JSON body; handled below.
  }
  if (!res.ok) {
    const msg =
      data && typeof data === "object" && "error" in data
        ? String((data as { error: unknown }).error)
        : "Something went wrong. Please try again.";
    throw new ApiError(res.status, msg);
  }
  return data as T;
}

export const api = {
  options: () => call<Options>("GET", "/options"),
  me: () => call<Me>("GET", "/me"),
  signInTelegram: (user: Record<string, unknown>) => call<Me>("POST", "/auth/telegram", user),
  signInDev: (telegramId: number) => call<Me>("POST", "/auth/dev", { telegram_id: telegramId }),
  signOut: () => call<void>("POST", "/auth/logout"),
  consent: () => call<Me>("POST", "/consent"),
  saveProfile: (p: { types: string[]; field: string; location: string; digest_hour: number }) =>
    call<Me>("PUT", "/profile", p),
  setPaused: (paused: boolean) => call<Me>("PUT", "/pause", { paused }),
  deleteAccount: () => call<void>("DELETE", "/me"),
  channels: () => call<{ channels: Channel[] }>("GET", "/channels").then((r) => r.channels),
  follow: (id: number, on: boolean) => call<void>(on ? "PUT" : "DELETE", `/channels/${id}/follow`),
  today: () => call<Today>("GET", "/today"),
};

// Where a signed-in user should go next.
export function nextPage(me: Me): string {
  if (!me.consented) return "/welcome";
  if (!me.signed_up) return "/profile";
  return "/today";
}

export function hourLabel(h: number): string {
  return `${String(h).padStart(2, "0")}:00`;
}
