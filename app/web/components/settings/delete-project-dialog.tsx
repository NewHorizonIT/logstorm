"use client";

import { useState } from "react";
import { CircleNotch } from "@phosphor-icons/react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";

interface Props {
  projectName: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onConfirm: () => Promise<void>;
  error: string | null;
}

export function DeleteProjectDialog({ projectName, open, onOpenChange, onConfirm, error }: Props) {
  const [confirmation, setConfirmation] = useState("");
  const [deleting, setDeleting] = useState(false);

  function handleOpenChange(isOpen: boolean) {
    if (!isOpen) setConfirmation("");
    onOpenChange(isOpen);
  }

  async function handleConfirm() {
    setDeleting(true);
    try {
      await onConfirm();
    } finally {
      setDeleting(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Delete Project</DialogTitle>
          <DialogDescription>
            This action is permanent and cannot be undone. All API keys for{" "}
            <strong>{projectName}</strong> will be revoked immediately. Any logs associated with
            this project will be removed in the background.
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-2">
          <p className="text-text-muted text-sm">
            Type <span className="text-text-primary font-mono">{projectName}</span> to confirm.
          </p>
          <Input
            value={confirmation}
            onChange={(e) => setConfirmation(e.target.value)}
            placeholder={projectName}
            autoComplete="off"
          />
        </div>

        {error && (
          <p className="border-status-danger/30 bg-status-danger-bg text-status-danger border px-3 py-2 text-xs">
            {error}
          </p>
        )}

        <DialogFooter>
          <Button variant="outline" onClick={() => handleOpenChange(false)} disabled={deleting}>
            Cancel
          </Button>
          <Button
            variant="destructive"
            onClick={() => void handleConfirm()}
            disabled={deleting || confirmation !== projectName}
          >
            {deleting && <CircleNotch size={14} className="animate-spin" />}
            Delete Project
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
