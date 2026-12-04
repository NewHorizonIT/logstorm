import { useEffect, useState } from "react";

import { getProjectBySlugApi, type ProjectResponse } from "@/lib/api/project";
import { useAuthStore } from "@/store/auth";

export function useProject(slug: string) {
  const isAuthReady = useAuthStore((s) => s.isAuthReady);
  const accessToken = useAuthStore((s) => s.accessToken);
  const [project, setProject] = useState<{
    project: ProjectResponse | null;
    isLoading: boolean;
    isError: string | null;
  }>({
    project: null,
    isLoading: true,
    isError: null,
  });

  useEffect(() => {
    let cancelled = false;

    if (!isAuthReady)
      return () => {
        cancelled = true;
      };
    if (!accessToken) {
      queueMicrotask(() => {
        if (!cancelled) setProject({ project: null, isLoading: false, isError: null });
      });
      return () => {
        cancelled = true;
      };
    }

    getProjectBySlugApi(slug)
      .then(({ data }) => {
        if (!cancelled) setProject({ project: data, isLoading: false, isError: null });
      })
      .catch((err: Error) => {
        if (!cancelled) setProject({ project: null, isLoading: false, isError: err.message });
      });

    return () => {
      cancelled = true;
    };
  }, [isAuthReady, accessToken, slug]);

  return { project: project.project, loading: project.isLoading, error: project.isError };
}
