"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { useMe } from "@/components/useMe";
import { api, type Today as TodayData } from "@/lib/api";

function formatDate(iso: string) {
  const [y, m, d] = iso.split("-").map(Number);
  return new Date(Date.UTC(y, m - 1, d)).toLocaleDateString("en-GB", {
    weekday: "long",
    day: "numeric",
    month: "long",
    timeZone: "UTC",
  });
}

export default function Today() {
  const { me, error: loadError } = useMe("signup");
  const [data, setData] = useState<TodayData | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!me) return;
    api
      .today()
      .then(setData)
      .catch((e) => setError(e instanceof Error ? e.message : "Could not load today's matches."));
  }, [me]);

  if (loadError || error) return <p className="error">{loadError || error}</p>;

  return (
    <>
      <div className="page-head">
        <h1>Today</h1>
        <p>{data ? `${formatDate(data.date)} · open matches from the past week` : " "}</p>
      </div>

      {data?.paused && (
        <div className="notice">
          Your daily digest is paused. <Link href="/profile">Resume it</Link>
        </div>
      )}

      {!data ? (
        <div className="stack">
          <div className="skeleton" />
          <div className="skeleton" />
          <div className="skeleton" />
        </div>
      ) : data.items.length === 0 ? (
        <div className="card stack">
          <p style={{ margin: 0 }}>
            <strong>No open matches yet.</strong>
          </p>
          <p className="muted" style={{ margin: 0 }}>
            New posts from your channels are checked all day. Following more channels, or widening your field or
            location, brings more matches.
          </p>
          <div className="actions">
            <Link href="/channels" className="btn small">
              Choose channels
            </Link>
            <Link href="/profile" className="btn secondary small">
              Edit goals
            </Link>
          </div>
        </div>
      ) : (
        <>
          <ol className="items stack">
            {data.items.map((it) => (
              <li key={it.id} className="card item">
                <span className="item-type">{it.type_label}</span>
                <h2 className="item-title">
                  <a href={it.link} target="_blank" rel="noopener noreferrer">
                    {it.title}
                  </a>
                </h2>
                {(it.organization || it.location) && (
                  <p className="item-meta">{[it.organization, it.location].filter(Boolean).join(", ")}</p>
                )}
                <span className={`deadline ${it.urgent ? "urgent" : ""}`}>{it.deadline_text}</span>
              </li>
            ))}
          </ol>
          {data.more > 0 && <p className="muted small section">{data.more} more not shown.</p>}
          <p className="muted small section">Always check the original post before applying.</p>
        </>
      )}
    </>
  );
}
