import { apiClient } from './apiClient';

/** Percentages are 0-100 and null when there is nothing to divide by yet. */
export interface ProgramAnalytics {
  fellows: number;
  applications: { total: number; by_stage: Record<string, number> };
  mcq: {
    started: number;
    completed: number;
    passed: number;
    pass_rate: number | null;
    avg_score: number | null;
    avg_minutes: number | null;
    hardest_questions: { question_id: string; text: string; answered: number; correct_rate: number }[];
  };
  ai_interview: {
    invited: number;
    started: number;
    completed: number;
    expired: number;
    completion_rate: number | null;
    avg_score: number | null;
    retakes: number;
  };
  sessions: {
    total: number;
    held: number;
    upcoming: number;
    avg_attendance_rate: number | null;
    good: number;
    warning: number;
    at_risk: number;
    mentor_rating: number | null;
    organizer_rating: number | null;
    feedback_responses: number;
  };
  workspace: {
    sessions_used: number;
    fellows_joined: number;
    code_runs: number;
    failed_runs: number;
    fellows_ran_code: number;
    error_rate: number | null;
    by_language: { language: string; runs: number }[];
    recent_sessions: { session_id: string; title: string; start_time: string; people: number; code_runs: number }[];
  };
  assignments: {
    published: number;
    expected: number;
    submitted: number;
    late: number;
    graded: number;
    submission_rate: number | null;
    avg_score: number | null;
  };
}

export type WorkspaceActivity = { kind: 'join' } | { kind: 'code_run'; language: string; ok: boolean };

export const analyticsService = {
  getProgramAnalytics: async (programId: string): Promise<ProgramAnalytics> => {
    const res = await apiClient.get<ProgramAnalytics>(`/programs/${programId}/analytics`);
    return res.data;
  },

  /** Records workspace use for the program's analytics. Never throws: analytics must not disturb a class. */
  recordWorkspaceActivity: async (sessionId: string, activity: WorkspaceActivity): Promise<void> => {
    try {
      await apiClient.post(`/sessions/${sessionId}/activity`, activity);
    } catch {
      // ignored on purpose
    }
  },
};
