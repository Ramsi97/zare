"use client";

import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { useMe } from "@/components/useMe";
import { api, hourLabel, type Options } from "@/lib/api";

const hours = Array.from({ length: 18 }, (_, i) => i + 5); // 05:00 to 22:00

export default function Profile() {
  const router = useRouter();
  const { me, setMe, error: loadError } = useMe("consent");
  const [opts, setOpts] = useState<Options | null>(null);
  const [types, setTypes] = useState<string[]>([]);
  const [field, setField] = useState("any");
  const [location, setLocation] = useState("any");
  const [hour, setHour] = useState(8);
  const [saving, setSaving] = useState(false);
  const [msg, setMsg] = useState("");
  const [error, setError] = useState("");
  const [confirmDelete, setConfirmDelete] = useState(false);

  useEffect(() => {
    api
      .options()
      .then(setOpts)
      .catch(() => setError("Could not load the form."));
  }, []);

  useEffect(() => {
    if (!me) return;
    setTypes(me.types);
    setField(me.field);
    setLocation(me.location);
    setHour(me.digest_hour);
  }, [me]);

  if (loadError) return <p className="error">{loadError}</p>;
  if (!me || !opts) return <div className="skeleton" />;
  const firstTime = !me.signed_up;

  async function save(e: React.FormEvent) {
    e.preventDefault();
    if (types.length === 0) {
      setError("Choose at least one kind of opportunity.");
      return;
    }
    setSaving(true);
    setError("");
    setMsg("");
    try {
      const updated = await api.saveProfile({ types, field, location, digest_hour: hour });
      setMe(updated);
      if (firstTime) {
        router.push("/channels");
        return;
      }
      setMsg("Saved. The bot uses these settings too.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not save.");
    }
    setSaving(false);
  }

  async function togglePause() {
    try {
      setMe(await api.setPaused(!me!.paused));
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not save.");
    }
  }

  async function signOut() {
    await api.signOut().catch(() => {});
    router.replace("/");
  }

  async function remove() {
    try {
      await api.deleteAccount();
      router.replace("/");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not delete.");
    }
  }

  const toggleType = (id: string) =>
    setTypes((t) => (t.includes(id) ? t.filter((x) => x !== id) : [...t, id]));

  return (
    <>
      <div className="page-head">
        <h1>{firstTime ? "What are you looking for?" : "Profile"}</h1>
        <p>{firstTime ? "Step 1 of 2. You can change this any time." : "Your goals and digest time."}</p>
      </div>

      {me.bot_blocked && (
        <div className="notice warn">
          You blocked the Zare bot, so digests are not being sent. Unblock it in Telegram and send /start to get them
          again.
        </div>
      )}

      <form onSubmit={save} className="card">
        <fieldset>
          <legend>Kinds of opportunity</legend>
          <p className="hint">Choose one or more.</p>
          <div className="chips">
            {opts.types.map((o) => (
              <label key={o.ID} className="chip">
                <input type="checkbox" checked={types.includes(o.ID)} onChange={() => toggleType(o.ID)} />
                <span>{o.Label}</span>
              </label>
            ))}
          </div>
        </fieldset>

        <fieldset>
          <legend>Your field</legend>
          <p className="hint">Posts that name no field are always included.</p>
          <div className="chips">
            {opts.fields.map((o) => (
              <label key={o.ID} className="chip">
                <input type="radio" name="field" checked={field === o.ID} onChange={() => setField(o.ID)} />
                <span>{o.Label}</span>
              </label>
            ))}
          </div>
        </fieldset>

        <fieldset>
          <legend>Location</legend>
          <p className="hint">Remote roles, scholarships and posts with no location are always included.</p>
          <div className="chips">
            {opts.locations.map((o) => (
              <label key={o.ID} className="chip">
                <input type="radio" name="location" checked={location === o.ID} onChange={() => setLocation(o.ID)} />
                <span>{o.Label}</span>
              </label>
            ))}
          </div>
        </fieldset>

        <fieldset>
          <legend>
            <label htmlFor="hour">Digest time</label>
          </legend>
          <p className="hint">Addis Ababa time. Days with nothing new send nothing.</p>
          <select id="hour" value={hour} onChange={(e) => setHour(Number(e.target.value))}>
            {(hours.includes(hour) ? hours : [hour, ...hours]).map((h) => (
              <option key={h} value={h}>
                {hourLabel(h)}
              </option>
            ))}
          </select>
        </fieldset>

        <div className="actions">
          <button className="btn" disabled={saving}>
            {firstTime ? "Next: choose channels" : saving ? "Saving…" : "Save"}
          </button>
          {msg && (
            <span className="muted small" role="status">
              {msg}
            </span>
          )}
        </div>
        {error && (
          <p className="error" role="alert" style={{ marginTop: 12 }}>
            {error}
          </p>
        )}
      </form>

      {!firstTime && (
        <>
          <section className="section card stack">
            <h2>Daily digest</h2>
            <p className="muted" style={{ margin: 0 }}>
              {me.paused ? "Paused. You will not get digests until you resume." : `On, every day at ${hourLabel(me.digest_hour)}.`}
            </p>
            <div className="actions">
              <button className="btn secondary small" onClick={togglePause}>
                {me.paused ? "Resume digests" : "Pause digests"}
              </button>
            </div>
          </section>

          <section className="section card stack">
            <h2>Account</h2>
            <p className="muted small" style={{ margin: 0 }}>
              Signed in as Telegram ID {me.telegram_id}.
            </p>
            <div className="actions">
              <button className="btn secondary small" onClick={signOut}>
                Sign out
              </button>
              {!confirmDelete ? (
                <button className="btn secondary small" onClick={() => setConfirmDelete(true)}>
                  Delete my data
                </button>
              ) : null}
            </div>
            {confirmDelete && (
              <div className="notice warn" role="alert">
                <p>
                  <strong>Delete everything?</strong> Your goals, channels and history are removed from the website
                  and the bot. This cannot be undone.
                </p>
                <div className="actions">
                  <button className="btn danger small" onClick={remove}>
                    Yes, delete
                  </button>
                  <button className="btn secondary small" onClick={() => setConfirmDelete(false)}>
                    Keep my account
                  </button>
                </div>
              </div>
            )}
          </section>
        </>
      )}
    </>
  );
}
