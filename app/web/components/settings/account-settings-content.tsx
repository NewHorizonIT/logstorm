"use client";

import { useState, useEffect } from "react";

import { useMe } from "@/lib/hooks/use-me";
import { updateProfileApi, type UserMeResponse } from "@/lib/api/user";
import { ApiError } from "@/lib/api/client";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Separator } from "@/components/ui/separator";
import { ChangePasswordForm } from "@/components/settings/change-password-form";

function formatDate(iso: string) {
  return new Date(iso).toLocaleDateString("en-US", {
    month: "long",
    day: "numeric",
    year: "numeric",
  });
}

export function AccountSettingsContent() {
  const { user, loading, error } = useMe();

  if (loading) {
    return (
      <div className="p-8">
        <div className="mb-8">
          <div className="bg-surface-active h-7 w-40 animate-pulse rounded" />
          <div className="bg-surface-active mt-2 h-4 w-56 animate-pulse rounded" />
        </div>
        <div className="space-y-4">
          {Array.from({ length: 3 }).map((_, i) => (
            <div key={i} className="bg-surface-active h-10 w-full animate-pulse rounded" />
          ))}
        </div>
      </div>
    );
  }

  if (error || !user) {
    return (
      <div className="p-8">
        <p className="text-status-danger text-sm">{error ?? "Failed to load account."}</p>
      </div>
    );
  }

  return <AccountSettingsForm user={user} />;
}

function AccountSettingsForm({ user }: { user: UserMeResponse }) {
  const [fullName, setFullName] = useState(user.full_name);
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [saveSuccess, setSaveSuccess] = useState(false);

  useEffect(() => {
    if (!saveSuccess) return;
    const t = setTimeout(() => setSaveSuccess(false), 3000);
    return () => clearTimeout(t);
  }, [saveSuccess]);

  async function handleSave(e: React.FormEvent) {
    e.preventDefault();
    setSaving(true);
    setSaveError(null);
    setSaveSuccess(false);
    try {
      await updateProfileApi({ full_name: fullName });
      setSaveSuccess(true);
    } catch (err) {
      setSaveError(err instanceof ApiError ? err.message : "Failed to save. Please try again.");
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className="p-8">
      <div className="mb-8">
        <h1 className="text-text-primary text-2xl font-semibold">Account Settings</h1>
        <p className="text-text-muted mt-1 text-sm">
          Manage your personal information and security.
        </p>
      </div>

      {/* Profile */}
      <section className="mb-10 max-w-xl">
        <h2 className="text-text-primary mb-4 text-base font-semibold">Profile</h2>

        <form onSubmit={(e) => void handleSave(e)} className="space-y-5">
          <div className="space-y-1.5">
            <Label htmlFor="full-name">Full Name</Label>
            <Input
              id="full-name"
              value={fullName}
              onChange={(e) => {
                setFullName(e.target.value);
                setSaveSuccess(false);
              }}
              required
            />
          </div>

          <div className="space-y-1.5">
            <Label>Email</Label>
            <p className="text-text-muted text-sm">{user.email}</p>
          </div>

          <div className="space-y-1.5">
            <Label>Member Since</Label>
            <p className="text-text-muted text-sm">{formatDate(user.created_at)}</p>
          </div>

          {saveError && (
            <p className="border-status-danger/30 bg-status-danger-bg text-status-danger border px-3 py-2 text-xs">
              {saveError}
            </p>
          )}

          {saveSuccess && (
            <p className="border-status-success/30 bg-status-success-bg text-status-success border px-3 py-2 text-xs">
              Changes saved.
            </p>
          )}

          <Button type="submit" size="sm" disabled={saving}>
            Save Changes
          </Button>
        </form>
      </section>

      <Separator />

      {/* Security */}
      <section className="mt-10 max-w-xl">
        <h2 className="text-text-primary mb-4 text-base font-semibold">Security</h2>
        <ChangePasswordForm />
      </section>
    </div>
  );
}
