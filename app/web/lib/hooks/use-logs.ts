"use client";

import { useState, useEffect, useCallback, useRef, useReducer } from "react";

import { searchLogsApi, type LogRecord } from "@/lib/api/log";
import { useAuthStore } from "@/store/auth";

const LIMIT = 100;

function timeRangeToFromTo(range: string): { from: string; to: string } {
  const now = new Date();
  const hours = ({ "1h": 1, "6h": 6, "24h": 24, "7d": 168 } as Record<string, number>)[range] ?? 1;
  return {
    from: new Date(now.getTime() - hours * 3_600_000).toISOString(),
    to: now.toISOString(),
  };
}

export interface LogQuery {
  level: string;
  service: string;
  text: string;
  timeRange: string;
}

type LogsState = {
  logs: LogRecord[];
  total: number;
  loading: boolean;
  loadingMore: boolean;
  error: string | null;
  offset: number;
};

type LogsAction =
  | { type: "RESET" }
  | { type: "LOAD_MORE" }
  | { type: "SUCCESS"; logs: LogRecord[]; total: number; append: boolean }
  | { type: "ERROR"; message: string; append: boolean };

const initialState: LogsState = {
  logs: [],
  total: 0,
  loading: true,
  loadingMore: false,
  error: null,
  offset: 0,
};

function logsReducer(state: LogsState, action: LogsAction): LogsState {
  switch (action.type) {
    case "RESET":
      return { ...initialState };
    case "LOAD_MORE":
      return { ...state, loadingMore: true, offset: state.offset + LIMIT };
    case "SUCCESS":
      return {
        ...state,
        logs: action.append ? [...state.logs, ...action.logs] : action.logs,
        total: action.total,
        loading: false,
        loadingMore: false,
        error: null,
      };
    case "ERROR":
      return {
        ...state,
        error: action.message,
        loading: action.append ? state.loading : false,
        loadingMore: false,
        logs: action.append ? state.logs : [],
        total: action.append ? state.total : 0,
      };
  }
}

export function useLogs(projectId: string | null, query: LogQuery) {
  const isAuthReady = useAuthStore((s) => s.isAuthReady);
  const accessToken = useAuthStore((s) => s.accessToken);

  const [state, dispatch] = useReducer(logsReducer, initialState);
  const [tick, setTick] = useState(0);
  const [debouncedText, setDebouncedText] = useState(query.text);

  // true when the next fetch should append (load more) rather than replace (fresh)
  const appendRef = useRef(false);

  useEffect(() => {
    const timer = setTimeout(() => setDebouncedText(query.text), 300);
    return () => clearTimeout(timer);
  }, [query.text]);

  // Reset to a fresh state whenever filters or project change — single dispatch avoids cascading renders.
  useEffect(() => {
    appendRef.current = false;
    dispatch({ type: "RESET" });
  }, [query.level, query.service, query.timeRange, debouncedText, projectId]);

  useEffect(() => {
    let cancelled = false;

    if (!isAuthReady)
      return () => {
        cancelled = true;
      };
    if (!accessToken) {
      queueMicrotask(() => {
        if (!cancelled) dispatch({ type: "SUCCESS", logs: [], total: 0, append: false });
      });
      return () => {
        cancelled = true;
      };
    }
    if (!projectId)
      return () => {
        cancelled = true;
      };

    const isAppend = appendRef.current;
    appendRef.current = false;

    const { from, to } = timeRangeToFromTo(query.timeRange);
    searchLogsApi(projectId, {
      ...(query.level ? { level: query.level } : {}),
      ...(query.service ? { service: query.service } : {}),
      ...(debouncedText ? { text: debouncedText } : {}),
      from,
      to,
      limit: LIMIT,
      offset: state.offset,
    })
      .then(({ data }) => {
        if (!cancelled)
          dispatch({ type: "SUCCESS", logs: data.logs ?? [], total: data.total, append: isAppend });
      })
      .catch((err: Error) => {
        if (!cancelled) dispatch({ type: "ERROR", message: err.message, append: isAppend });
      });

    return () => {
      cancelled = true;
    };
  }, [
    isAuthReady,
    accessToken,
    projectId,
    query.level,
    query.service,
    query.timeRange,
    debouncedText,
    state.offset,
    tick,
  ]);

  // Auto-refresh every 30 seconds — always resets to the first page
  useEffect(() => {
    const interval = setInterval(() => {
      appendRef.current = false;
      dispatch({ type: "RESET" });
      setTick((t) => t + 1);
    }, 30_000);
    return () => clearInterval(interval);
  }, []);

  const refresh = useCallback(() => {
    appendRef.current = false;
    dispatch({ type: "RESET" });
    setTick((t) => t + 1);
  }, []);

  const loadMore = useCallback(() => {
    appendRef.current = true;
    dispatch({ type: "LOAD_MORE" });
  }, []);

  const hasMore = state.logs.length > 0 && state.logs.length < state.total;

  return {
    logs: state.logs,
    total: state.total,
    loading: state.loading,
    loadingMore: state.loadingMore,
    error: state.error,
    refresh,
    loadMore,
    hasMore,
  };
}
