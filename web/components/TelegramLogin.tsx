"use client";

import { useEffect, useRef } from "react";

type TelegramUser = Record<string, unknown>;

declare global {
  interface Window {
    onZareTelegramAuth?: (user: TelegramUser) => void;
  }
}

// The official Telegram Login Widget. Telegram signs the user data with the
// bot token; the API checks that signature before creating a session.
// request-access=write lets the bot send the daily digest to someone who
// signs up here without ever opening the bot.
export function TelegramLogin({ bot, onAuth }: { bot: string; onAuth: (user: TelegramUser) => void }) {
  const box = useRef<HTMLDivElement>(null);
  const cb = useRef(onAuth);
  cb.current = onAuth;

  useEffect(() => {
    const el = box.current;
    if (!el || !bot) return;
    window.onZareTelegramAuth = (user) => cb.current(user);
    const s = document.createElement("script");
    s.src = "https://telegram.org/js/telegram-widget.js?22";
    s.async = true;
    s.setAttribute("data-telegram-login", bot);
    s.setAttribute("data-size", "large");
    s.setAttribute("data-radius", "999");
    s.setAttribute("data-request-access", "write");
    s.setAttribute("data-onauth", "onZareTelegramAuth(user)");
    el.replaceChildren(s);
    return () => {
      el.replaceChildren();
      delete window.onZareTelegramAuth;
    };
  }, [bot]);

  return <div ref={box} style={{ minHeight: 48 }} />;
}
