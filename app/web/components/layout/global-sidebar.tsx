"use client";

import { useState } from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { Lightning, SquaresFour, Gear, SidebarSimple } from "@phosphor-icons/react";

import { cn } from "@/lib/utils";
import { SidebarUserFooter } from "@/components/layout/sidebar-user-footer";

type NavItem = {
  icon: React.ComponentType<{ size?: number; className?: string }>;
  label: string;
  href: string;
};

const navItems: NavItem[] = [
  { icon: SquaresFour, label: "All Projects", href: "/projects" },
  { icon: Gear, label: "Account Settings", href: "/settings" },
];

function NavLink({ item, collapsed }: { item: NavItem; collapsed: boolean }) {
  const pathname = usePathname();
  const isActive = pathname === item.href || pathname.startsWith(item.href + "/");

  return (
    <Link
      href={item.href}
      title={collapsed ? item.label : undefined}
      className={cn(
        "rounded-control flex items-center gap-3 px-3 py-2.5 text-sm font-medium transition-colors",
        collapsed && "justify-center px-2",
        isActive
          ? "bg-accent-brand/15 text-accent-brand"
          : "text-text-muted hover:bg-surface-active hover:text-text-primary",
      )}
    >
      <item.icon size={17} />
      {!collapsed && <span>{item.label}</span>}
    </Link>
  );
}

export function GlobalSidebar() {
  const [collapsed, setCollapsed] = useState(false);

  return (
    <aside
      className={cn(
        "border-border-divider bg-bg-sidebar flex h-screen shrink-0 flex-col border-r transition-all duration-200",
        collapsed ? "w-16" : "w-64",
      )}
    >
      {/* Logo + toggle */}
      <div
        className={cn(
          "flex items-center px-4 py-5",
          collapsed ? "justify-center" : "justify-between",
        )}
      >
        {!collapsed && (
          <div className="flex items-center gap-2">
            <Lightning size={18} weight="fill" className="text-accent-brand" />
            <span className="text-text-primary text-sm font-semibold">LogStorm</span>
          </div>
        )}
        <button
          onClick={() => setCollapsed((v) => !v)}
          className="rounded-control text-text-muted hover:bg-surface-active hover:text-text-primary flex size-7 items-center justify-center transition-colors"
          title={collapsed ? "Expand sidebar" : "Collapse sidebar"}
        >
          <SidebarSimple size={16} />
        </button>
      </div>

      {/* Nav */}
      <nav className="flex flex-1 flex-col gap-1 px-3 py-2">
        {navItems.map((item) => (
          <NavLink key={item.href} item={item} collapsed={collapsed} />
        ))}
      </nav>

      <SidebarUserFooter collapsed={collapsed} />
    </aside>
  );
}
