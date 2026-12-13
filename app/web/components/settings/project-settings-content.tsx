"use client";

import { useState, useEffect } from "react";
import { useRouter } from "next/navigation";

import { useProject } from "@/lib/hooks/use-project";
import { updateProjectApi, deleteProjectApi, type ProjectResponse } from "@/lib/api/project";
import { ApiError } from "@/lib/api/client";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { Badge } from "@/components/ui/badge";
import { Separator } from "@/components/ui/separator";
import { DeleteProjectDialog } from "@/components/settings/delete-project-dialog";

function formatDate(iso: string) {
  return new Date(iso).toLocaleDateString("en-US", {
    month: "long",
    day: "numeric",
    year: "numeric",
  });
}

interface Props {
  slug: string;
}

export function ProjectSettingsContent({ slug }: Props) {
  const { project, loading, error } = useProject(slug);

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

  if (error || !project) {
    return (
      <div className="p-8">
        <p className="text-status-danger text-sm">{error ?? "Project not found."}</p>
      </div>
    );
  }

  return <ProjectSettingsForm project={project} />;
}

function ProjectSettingsForm({ project }: { project: ProjectResponse }) {
  const router = useRouter();

  const [name, setName] = useState(project.name);
  const [description, setDescription] = useState(project.description);
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [saveSuccess, setSaveSuccess] = useState(false);

  const [deleteOpen, setDeleteOpen] = useState(false);
  const [deleteError, setDeleteError] = useState<string | null>(null);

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
      await updateProjectApi(project.id, { name, description });
      setSaveSuccess(true);
    } catch (err) {
      setSaveError(err instanceof ApiError ? err.message : "Failed to save. Please try again.");
    } finally {
      setSaving(false);
    }
  }

  async function handleDelete() {
    setDeleteError(null);
    try {
      await deleteProjectApi(project.id);
      router.push("/projects");
    } catch (err) {
      setDeleteError(err instanceof ApiError ? err.message : "Failed to delete. Please try again.");
    }
  }

  return (
    <div className="p-8">
      <div className="mb-8">
        <h1 className="text-text-primary text-2xl font-semibold">Settings</h1>
        <p className="text-text-muted mt-1 text-sm">
          Manage settings for <span className="text-text-primary font-medium">{project.name}</span>.
        </p>
      </div>

      {/* General */}
      <section className="mb-10 max-w-xl">
        <h2 className="text-text-primary mb-4 text-base font-semibold">General</h2>

        <form onSubmit={(e) => void handleSave(e)} className="space-y-5">
          <div className="space-y-1.5">
            <Label htmlFor="project-name">Name</Label>
            <Input
              id="project-name"
              value={name}
              onChange={(e) => {
                setName(e.target.value);
                setSaveSuccess(false);
              }}
              required
            />
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="project-description">Description</Label>
            <Textarea
              id="project-description"
              value={description}
              onChange={(e) => {
                setDescription(e.target.value);
                setSaveSuccess(false);
              }}
              rows={3}
              placeholder="Optional description"
            />
          </div>

          <div className="flex items-center gap-2 space-y-1.5">
            <Label>Slug</Label>
            <div className="">
              <code className="border-border-input bg-surface text-text-subtle rounded-control border px-3 py-2 font-mono text-sm">
                {project.slug}
              </code>
            </div>
          </div>

          <div className="flex items-center gap-2">
            <Label>Environment</Label>
            <div>
              <Badge variant="neutral" className="capitalize">
                {project.environment}
              </Badge>
            </div>
          </div>

          <div className="space-y-1.5">
            <Label>Created</Label>
            <p className="text-text-muted text-sm">{formatDate(project.created_at)}</p>
          </div>

          <div className="space-y-1.5">
            <Label>Log retention</Label>
            <p className="text-text-muted text-sm">
              Logs are retained for {project.log_retention_days} days
            </p>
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

      {/* Danger Zone */}
      <section className="mt-10 max-w-xl">
        <h2 className="text-status-danger mb-4 text-base font-semibold">Danger Zone</h2>
        <div className="border-status-danger/30 rounded-control border p-5">
          <div className="flex items-center justify-between gap-4">
            <div>
              <p className="text-text-primary text-sm font-medium">Delete this project</p>
              <p className="text-text-muted mt-0.5 text-xs">
                Permanently delete <strong>{project.name}</strong> and all its data. This cannot be
                undone.
              </p>
            </div>
            <Button variant="destructive" size="sm" onClick={() => setDeleteOpen(true)}>
              Delete Project
            </Button>
          </div>
        </div>
      </section>

      <DeleteProjectDialog
        projectName={project.name}
        open={deleteOpen}
        onOpenChange={(isOpen) => {
          if (!isOpen) setDeleteError(null);
          setDeleteOpen(isOpen);
        }}
        onConfirm={handleDelete}
        error={deleteError}
      />
    </div>
  );
}
