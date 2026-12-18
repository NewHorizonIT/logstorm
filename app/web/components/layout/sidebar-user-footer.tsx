"use client";

import { cn } from "@/lib/utils";
import { ThemeToggle } from "@/components/layout/theme-toggle";
import { useMe } from "@/lib/hooks/use-me";

function initials(fullName: string): string {
  return fullName
    .trim()
    .split(/\s+/)
    .slice(0, 2)
    .map((w) => w[0].toUpperCase())
    .join("");
}

export function SidebarUserFooter({ collapsed }: { collapsed: boolean }) {
  const { user } = useMe();

  return (
    <div className="border-border-divider border-t px-3 py-4">
      <div className={cn("flex items-center gap-2.5", collapsed && "justify-center")}>
        <div className="rounded-pill bg-avatar text-text-primary flex size-7 shrink-0 items-center justify-center text-[11px] font-semibold">
          {user ? initials(user.full_name) : "…"}
        </div>
        {!collapsed && (
          <div className="min-w-0 flex-1">
            <p className="text-text-primary truncate text-xs font-medium">
              {user?.full_name ?? "—"}
            </p>
            <p className="text-text-subtle truncate text-[11px]">{user?.email ?? "—"}</p>
          </div>
        )}
        {!collapsed && <ThemeToggle />}
      </div>
    </div>
  );
}
