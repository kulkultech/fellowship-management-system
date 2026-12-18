import { apiClient } from './apiClient';
import type {
  AuthResponse,
  CandidateRegistrationPayload,
  CompanyRegistrationPayload,
  RegistrationResponse,
  UpdateProfilePayload,
  User,
  InvitationDetails,
  AcceptInvitePayload,
} from './types';

// The Turnstile token for routes that create accounts or send email (see useBotCheck)
const botCheck = (token?: string) => (token ? { headers: { 'X-Turnstile-Token': token } } : undefined);

export const authService = {
  login: async (email: string, password: string): Promise<AuthResponse> => {
    const { data } = await apiClient.post<AuthResponse>('/auth/login', { email, password });
    return data;
  },

  registerCandidate: async (payload: CandidateRegistrationPayload, botToken?: string): Promise<RegistrationResponse> => {
    const { data } = await apiClient.post<RegistrationResponse>('/auth/register-candidate', payload, botCheck(botToken));
    return data;
  },

  registerCompany: async (payload: CompanyRegistrationPayload, botToken?: string): Promise<RegistrationResponse> => {
    const { data } = await apiClient.post<RegistrationResponse>('/auth/register-company', payload, botCheck(botToken));
    return data;
  },

  activateAccount: async (token: string): Promise<AuthResponse> => {
    const { data } = await apiClient.post<AuthResponse>('/auth/activate', { token });
    return data;
  },

  resendActivation: async (email: string, botToken?: string): Promise<{ message: string }> => {
    const { data } = await apiClient.post<{ message: string }>('/auth/resend-activation', { email }, botCheck(botToken));
    return data;
  },

  forgotPassword: async (email: string, botToken?: string): Promise<{ message: string }> => {
    const { data } = await apiClient.post<{ message: string }>('/auth/forgot-password', { email }, botCheck(botToken));
    return data;
  },

  verifyResetToken: async (token: string): Promise<{ valid: boolean; email?: string }> => {
    const { data } = await apiClient.get<{ valid: boolean; email?: string }>(
      `/auth/reset-password/verify?token=${encodeURIComponent(token)}`
    );
    return data;
  },

  resetPassword: async (token: string, password: string): Promise<{ message: string }> => {
    const { data } = await apiClient.post<{ message: string }>('/auth/reset-password', { token, password });
    return data;
  },

  getInvitation: async (token: string): Promise<InvitationDetails> => {
    const { data } = await apiClient.get<InvitationDetails>(`/auth/invitations/${token}`);
    return data;
  },

  acceptInvitation: async (
    token: string,
    payload: AcceptInvitePayload
  ): Promise<{ message: string; user: User; redirect_url: string }> => {
    const { data } = await apiClient.post<{ message: string; user: User; redirect_url: string }>(
      `/auth/invitations/${token}/accept`,
      payload
    );
    return data;
  },

  logout: async (): Promise<void> => {
    await apiClient.post('/auth/logout');
  },

  me: async (): Promise<User> => {
    const { data } = await apiClient.get<User>('/auth/me');
    return data;
  },

  updateProfile: async (payload: UpdateProfilePayload): Promise<User> => {
    const { data } = await apiClient.put<User>('/auth/profile', payload);
    return data;
  },
};
