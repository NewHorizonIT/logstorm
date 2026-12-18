"use client";

import { useEffect } from "react";
import { useRouter } from "next/navigation";
import { CircleNotch } from "@phosphor-icons/react";

import { useAuthStore } from "@/store/auth";

// Renders the app shell only for a signed-in user. AuthInitializer resolves the
// session (via the refresh-token cookie); until it has, show a loader instead of
// flashing protected pages, and send anyone without a session to /login.
export function AuthGuard({ children }: { children: React.ReactNode }) {
  const router = useRouter();
  const isAuthReady = useAuthStore((s) => s.isAuthReady);
  const user = useAuthStore((s) => s.user);

  useEffect(() => {
    if (isAuthReady && !user) router.replace("/login");
  }, [isAuthReady, user, router]);

  if (!isAuthReady || !user) {
    return (
      <div className="text-text-muted flex flex-1 items-center justify-center">
        <CircleNotch size={20} className="animate-spin" />
      </div>
    );
  }

  return <>{children}</>;
}
