"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { useMe } from "@/components/useMe";
import { api, nextPage } from "@/lib/api";

// Consent, the same terms as the bot's first message.
export default function Welcome() {
  const router = useRouter();
  const { me, error: loadError } = useMe("account");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (me?.consented) router.replace(nextPage(me));
  }, [me, router]);

  async function agree() {
    setBusy(true);
    setError("");
    try {
      router.replace(nextPage(await api.consent()));
    } catch (e) {
      setError(e instanceof Error ? e.message : "Could not save. Please try again.");
      setBusy(false);
    }
  }

  if (loadError) return <p className="error">{loadError}</p>;
  if (!me || me.consented) return <div className="skeleton" />;

  return (
    <>
      <div className="page-head">
        <h1>Welcome to Zare</h1>
        <p>Before we start, here is what Zare keeps about you.</p>
      </div>
      <div className="card prose">
        <p>
          Each day Zare sends you one short message with new internships, jobs, scholarships and events from Telegram
          channels that agreed to take part, with a link to every original post.
        </p>
        <p>
          <strong>What we store:</strong> your Telegram ID, the choices you make, the channels you follow, and which
          opportunities we sent you.
        </p>
        <p>
          <strong>What we don&apos;t store:</strong> your name, phone number or messages.
        </p>
        <p className="small muted">
          You can delete everything at any time. <Link href="/privacy">Full privacy details</Link>.
        </p>
        <div className="actions">
          <button className="btn" onClick={agree} disabled={busy}>
            I agree, let&apos;s start
          </button>
        </div>
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
      </div>
    </>
  );
}
