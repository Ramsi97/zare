import Link from "next/link";

// The sample is made up. Real opportunities are shown only to signed-in
// users until channel owners agree to public pages.
const sample = [
  { title: "Backend Developer Intern", meta: "Kifiya, Addis Ababa", deadline: "Apply by 30 Dec." },
  { title: "Junior Accountant", meta: "Dashen Bank, Hawassa", deadline: "Closes tomorrow.", urgent: true },
  { title: "MSc Scholarship in Data Science", meta: "Abroad, fully funded", deadline: "No deadline given." },
];

export default function Home() {
  return (
    <>
      <section className="hero">
        <p className="hero-mark" lang="am">
          ዛሬ · today
        </p>
        <h1>What happened today, for you.</h1>
        <p className="lead">
          One short Telegram message a day with new internships, jobs, scholarships and events from channels that
          agreed to take part. Every item links to the original post.
        </p>
        <div className="actions">
          <Link href="/signin" className="btn">
            Sign in with Telegram
          </Link>
          <Link href="/privacy" className="btn secondary">
            What we store
          </Link>
        </div>
      </section>

      <section className="section">
        <div className="card sample" aria-label="Sample digest">
          <span className="sample-label">Sample</span>
          <strong>Zare for you: 1 internship, 1 job, 1 scholarship</strong>
          <ol>
            {sample.map((s) => (
              <li key={s.title}>
                <span style={{ fontWeight: 600 }}>{s.title}</span>
                <br />
                <span className="muted small">
                  {s.meta}. {s.urgent ? <strong className="error">{s.deadline}</strong> : s.deadline}
                </span>
              </li>
            ))}
          </ol>
          <p className="muted small" style={{ margin: 0 }}>
            Always check the original post before applying.
          </p>
        </div>
      </section>

      <section className="section">
        <h2>How it works</h2>
        <ol className="steps">
          <li>
            <strong>Say what you are looking for.</strong> Internships, jobs, scholarships or events; your field;
            where you want to work.
          </li>
          <li>
            <strong>Follow recommended channels.</strong> We rank the channels that agreed to take part by how many
            recent posts match you.
          </li>
          <li>
            <strong>Get one message a day.</strong> At the time you choose, in Telegram. Reposts appear once, and
            nothing is sent twice. Quiet days send nothing.
          </li>
        </ol>
      </section>

      <section className="section">
        <h2>Run a channel?</h2>
        <p>
          Zare only reads channels whose owners agree in writing. Add the bot to your channel as an admin and we will
          ask for your permission before anything is stored. You can leave at any time and your posts are deleted.
        </p>
      </section>
    </>
  );
}
