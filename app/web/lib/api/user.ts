import { apiRequest, apiRequestNoContent } from "@/lib/api/client";

export interface UserMeResponse {
  id: string;
  email: string;
  full_name: string;
  status: string;
  is_verified: boolean;
  created_at: string;
}

export function getMeApi() {
  return apiRequest<{ data: UserMeResponse }>("/users/me");
}

export function updateProfileApi(body: { full_name: string }) {
  return apiRequest<{ data: UserMeResponse }>("/users/me", { method: "PUT", body });
}

export function changePasswordApi(body: { current_password: string; new_password: string }) {
  return apiRequestNoContent("/users/me/password", { method: "PUT", body });
}
