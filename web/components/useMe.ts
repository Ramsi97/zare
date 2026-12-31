"use client";

import { useRouter } from "next/navigation";
import { useCallback, useEffect, useState } from "react";
import { api, ApiError, type Me } from "@/lib/api";

type Need = "account" | "consent" | "signup";

// useMe loads the signed-in user and sends them to the right page if they
// are not far enough along: sign in, then consent, then set goals.
export function useMe(need: Need) {
  const router = useRouter();
  const [me, setMe] = useState<Me | null>(null);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      const m = await api.me();
      if (need !== "account" && !m.consented) return router.replace("/welcome");
      if (need === "signup" && !m.signed_up) return router.replace("/profile");
      setMe(m);
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) return router.replace("/signin");
      setError(e instanceof Error ? e.message : "Could not load your account.");
    }
  }, [need, router]);

  useEffect(() => {
    load();
  }, [load]);

  return { me, setMe, error };
}
