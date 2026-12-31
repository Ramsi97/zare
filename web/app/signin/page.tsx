"use client";

import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { TelegramLogin } from "@/components/TelegramLogin";
import { api, ApiError, nextPage, type Me, type Options } from "@/lib/api";

export default function SignIn() {
  const router = useRouter();
  const [opts, setOpts] = useState<Options | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [devId, setDevId] = useState("");

  useEffect(() => {
    // Already signed in? Skip this page.
    api
      .me()
      .then((me) => router.replace(nextPage(me)))
      .catch((e) => {
        if (!(e instanceof ApiError && e.status === 401)) setError("Could not reach Zare. Please try again.");
      });
    api
      .options()
      .then(setOpts)
      .catch(() => setError("Could not reach Zare. Please try again."));
  }, [router]);

  async function finish(p: Promise<Me>) {
    setBusy(true);
    setError("");
    try {
      router.replace(nextPage(await p));
    } catch (e) {
      setError(e instanceof Error ? e.message : "Sign-in failed.");
      setBusy(false);
    }
  }

  return (
    <>
      <div className="page-head">
        <h1>Sign in</h1>
        <p>Use your Telegram account, so the website and the bot share your settings.</p>
      </div>

      <div className="card stack">
        {opts?.bot_username ? (
          <>
            <TelegramLogin bot={opts.bot_username} onAuth={(u) => finish(api.signInTelegram(u))} />
            <p className="muted small">
              Telegram asks you to confirm, and to let @{opts.bot_username} message you. That is how your daily digest
              arrives. We never see your phone number.
            </p>
          </>
        ) : opts ? (
          <p className="muted">Telegram sign-in is not set up on this server yet.</p>
        ) : (
          <div className="skeleton" style={{ height: 48 }} />
        )}
        {busy && <p className="muted">Signing you in…</p>}
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
      </div>

      {opts?.bot_username && (
        <p className="muted small section">
          Prefer Telegram only? Open{" "}
          <a href={`https://t.me/${opts.bot_username}`} rel="noopener">
            @{opts.bot_username}
          </a>{" "}
          and press Start.
        </p>
      )}

      {opts?.dev_login && (
        <form
          className="card stack section"
          onSubmit={(e) => {
            e.preventDefault();
            const id = Number(devId);
            if (Number.isInteger(id) && id > 0) finish(api.signInDev(id));
          }}
        >
          <strong>Development sign-in</strong>
          <p className="muted small" style={{ margin: 0 }}>
            Only shown on localhost with API_DEV_LOGIN=1. Signs in as any Telegram ID without checking.
          </p>
          <label htmlFor="dev-id" className="small">
            Telegram ID
          </label>
          <input
            id="dev-id"
            type="number"
            inputMode="numeric"
            min={1}
            value={devId}
            onChange={(e) => setDevId(e.target.value)}
          />
          <div>
            <button className="btn secondary" disabled={busy || !devId}>
              Sign in for testing
            </button>
          </div>
        </form>
      )}
    </>
  );
}
