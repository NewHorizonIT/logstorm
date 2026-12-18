import { AuthGuard } from "@/components/auth/auth-guard";
import { AuthInitializer } from "@/components/auth/auth-initializer";

export default function AppLayout({ children }: { children: React.ReactNode }) {
  return (
    <div suppressHydrationWarning className="bg-bg-base flex h-screen">
      <AuthInitializer />
      <AuthGuard>{children}</AuthGuard>
    </div>
  );
}
