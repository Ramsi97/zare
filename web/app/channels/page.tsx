"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { useMe } from "@/components/useMe";
import { api, type Channel } from "@/lib/api";

export default function Channels() {
  const { me, error: loadError } = useMe("signup");
  const [list, setList] = useState<Channel[] | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState<number | null>(null);

  useEffect(() => {
    if (!me) return;
    api
      .channels()
      .then(setList)
      .catch((e) => setError(e instanceof Error ? e.message : "Could not load channels."));
  }, [me]);

  async function toggle(c: Channel) {
    setBusy(c.id);
    setError("");
    try {
      await api.follow(c.id, !c.following);
      setList((l) => l!.map((x) => (x.id === c.id ? { ...x, following: !c.following } : x)));
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save.");
    }
    setBusy(null);
  }

  if (loadError) return <p className="error">{loadError}</p>;
  const following = list?.filter((c) => c.following).length ?? 0;

  return (
    <>
      <div className="page-head">
        <h1>Channels</h1>
        <p>Ranked by how many posts from the past 30 days match your goals. Your digest comes from channels you follow.</p>
      </div>

      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}

      {!list ? (
        <div className="stack">
          <div className="skeleton" />
          <div className="skeleton" />
        </div>
      ) : list.length === 0 ? (
        <div className="card">
          <p style={{ margin: 0 }}>No channels have joined yet. Check back soon.</p>
        </div>
      ) : (
        <ul className="items stack">
          {list.map((c) => (
            <li key={c.id} className="card channel">
              <div style={{ minWidth: 0 }}>
                <p className="channel-name">{c.title || c.username}</p>
                <p className="item-meta">
                  {c.link ? (
                    <a href={c.link} target="_blank" rel="noopener noreferrer">
                      @{c.username}
                    </a>
                  ) : (
                    "Private channel"
                  )}
                  {" · "}
                  {c.matches > 0 ? (
                    <span className="badge">
                      {c.matches} {c.matches === 1 ? "match" : "matches"}
                    </span>
                  ) : (
                    "no recent matches"
                  )}
                </p>
              </div>
              <button
                className={`btn small ${c.following ? "secondary" : ""}`}
                aria-pressed={c.following}
                onClick={() => toggle(c)}
                disabled={busy === c.id}
              >
                {c.following ? "Following" : "Follow"}
              </button>
            </li>
          ))}
        </ul>
      )}

      {list && list.length > 0 && (
        <div className="actions section">
          <Link href="/today" className="btn" aria-disabled={following === 0}>
            {following === 0 ? "Follow at least one to get a digest" : "See today's matches"}
          </Link>
        </div>
      )}
    </>
  );
}
