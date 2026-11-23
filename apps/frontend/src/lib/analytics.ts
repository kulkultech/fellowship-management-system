import { trackFirebaseEvent } from './firebase';

/**
 * Usage events sent to Firebase / Google Analytics, one name per thing people do in each section.
 * Params carry ids, languages and scores only, never names or email addresses.
 */
export type AnalyticsEvent =
  | 'application_submitted'
  | 'mcq_test_started'
  | 'mcq_test_submitted'
  | 'ai_interview_started'
  | 'ai_interview_answer_submitted'
  | 'ai_interview_completed'
  | 'workspace_opened'
  | 'workspace_file_opened'
  | 'workspace_code_run'
  | 'session_checked_in'
  | 'session_feedback_submitted'
  | 'assignment_submitted'
  | 'analytics_viewed';

export function trackEvent(event: AnalyticsEvent, params?: Record<string, string | number | boolean | undefined>) {
  const clean: Record<string, string | number | boolean> = {};
  for (const [key, value] of Object.entries(params || {})) {
    if (value !== undefined && value !== '') clean[key] = value;
  }
  void trackFirebaseEvent(event, clean);
}
