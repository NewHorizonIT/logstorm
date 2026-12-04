import { useEffect, useState } from "react";

import { getMeApi, type UserMeResponse } from "@/lib/api/user";
import { useAuthStore } from "@/store/auth";

// Each component that calls useMe issues its own fetch — no shared cache.
// If this hook is ever used in multiple mounted components simultaneously,
// migrate to SWR/React Query with key "/users/me" to deduplicate requests.
export function useMe() {
  const isAuthReady = useAuthStore((s) => s.isAuthReady);
  const accessToken = useAuthStore((s) => s.accessToken);
  const [state, setState] = useState<{
    user: UserMeResponse | null;
    isLoading: boolean;
    isError: string | null;
  }>({ user: null, isLoading: true, isError: null });

  useEffect(() => {
    if (!isAuthReady) return;
    if (!accessToken) {
      queueMicrotask(() => setState({ user: null, isLoading: false, isError: null }));
      return;
    }

    getMeApi()
      .then(({ data }) => setState({ user: data, isLoading: false, isError: null }))
      .catch((err: Error) => setState({ user: null, isLoading: false, isError: err.message }));
  }, [isAuthReady, accessToken]);

  return { user: state.user, loading: state.isLoading, error: state.isError };
}
