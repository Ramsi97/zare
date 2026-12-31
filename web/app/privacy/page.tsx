import type { Metadata } from "next";

export const metadata: Metadata = { title: "Privacy" };

// Keep this in step with the bot's /privacy text (internal/bot/bot.go).
export default function Privacy() {
  return (
    <article className="prose">
      <div className="page-head">
        <h1>Privacy</h1>
        <p>What Zare stores, why, and how to remove it.</p>
      </div>

      <h2>What Zare stores about you</h2>
      <ul>
        <li>Your Telegram user ID, so the bot can message you and the website and bot share one account.</li>
        <li>Your choices: what you are looking for, your field, location and digest time.</li>
        <li>The channels you follow, and which opportunities were sent to you, so nothing is sent twice.</li>
        <li>
          If you sign in on the website: a sign-in session, kept for 30 days or until you sign out. Only a scrambled
          copy of the session key is stored.
        </li>
      </ul>

      <h2>What Zare does not store</h2>
      <p>
        Your name, username, profile photo, phone number, contacts or messages. When you sign in, Telegram shares
        your name and username with this website; they are not saved.
      </p>

      <h2>Where posts come from</h2>
      <p>
        Only from channels whose owners agreed in writing. Each post is read once by an AI service (Groq) to find the
        type, deadline and other details. Telegram data is never used to train AI models. Member lists, comments and
        private messages are never collected.
      </p>

      <h2>Your control</h2>
      <ul>
        <li>Pause digests at any time on your Profile page, or with /pause in the bot.</li>
        <li>
          Delete your account on your Profile page, or with /delete in the bot. Everything about you is removed at
          once, from both.
        </li>
      </ul>
    </article>
  );
}
