export interface Organization {
  id: string;
  slug: string;
  name: string;
  contact_email?: string;
  logo_url?: string;
  status: 'pending_approval' | 'approved' | 'rejected';
  created_at?: string;
  updated_at?: string;
}

export interface Track {
  id: string;
  program_id?: string;
  question_set_id?: string;
  question_set_name?: string;
  slug: string;
  name: string;
  description?: string;
  enable_mcq: boolean;
  logic_test_duration_minutes: number;
  logic_test_passing_score: number;
  allow_retake: boolean;
  enable_ai_interview: boolean;
  ai_interview_instructions?: string;
  ai_interview_questions?: string[];
  ai_interview_rubric?: AIInterviewRubric;
  question_count?: number;
  created_at?: string;
  updated_at?: string;
}

export interface QuestionSet {
  id: string;
  organization_id?: string;
  program_id?: string;
  name: string;
  description?: string;
  category: string;
  duration_minutes: number;
  passing_score: number;
  questions: MCQQuestion[];
  total_questions?: number;
  tracks_count?: number;
  assigned_tracks?: string[];
  created_at?: string;
  updated_at?: string;
}

export interface CreateQuestionSetPayload {
  organization_id?: string;
  program_id?: string;
  name: string;
  description?: string;
  category?: string;
  duration_minutes?: number;
  passing_score?: number;
  questions?: MCQQuestion[];
}

export interface UpdateQuestionSetPayload {
  name: string;
  description?: string;
  category?: string;
  duration_minutes?: number;
  passing_score?: number;
  questions?: MCQQuestion[];
}

export interface ApplicationStageItem {
  step_number: number;
  title: string;
  description: string;
}

export type FormFieldType = 'text' | 'textarea' | 'select' | 'radio' | 'url' | 'number' | 'file';

export interface StandardFieldConfig {
  enabled: boolean;
  required: boolean;
  options?: string[];
}

export interface CustomFormField {
  id: string;
  label: string;
  type: FormFieldType;
  placeholder?: string;
  required: boolean;
  options?: string[];
  help_text?: string;
}

export interface ApplicationFormSchema {
  title?: string;
  description?: string;
  submit_button_text?: string;
  fields: Record<string, StandardFieldConfig>;
  custom_fields: CustomFormField[];
  field_order?: string[];
}

export interface EmailTemplateConfig {
  enabled: boolean;
  subject: string;
  headline: string;
  body: string;
  button_text?: string;
}

export interface ProgramEmailTemplates {
  application_received?: EmailTemplateConfig;
  test_result_passed?: EmailTemplateConfig;
  test_result_failed?: EmailTemplateConfig;
  ai_interview_invitation?: EmailTemplateConfig;
  final_interview?: EmailTemplateConfig;
  rejection?: EmailTemplateConfig;
}

export interface Program {
  id: string;
  organization_id?: string;
  org_slug?: string;
  org_name?: string;
  question_set_id?: string;
  question_set_name?: string;
  question_count?: number;
  slug: string;
  name: string;
  description: string;
  image_url?: string;
  open_date: string;
  end_date: string;
  enable_mcq: boolean;
  logic_test_duration_minutes: number;
  logic_test_passing_score: number;
  allow_retake: boolean;
  enable_ai_interview: boolean;
  ai_interview_instructions?: string;
  ai_interview_questions?: string[];
  ai_interview_rubric?: AIInterviewRubric;
  application_stages?: ApplicationStageItem[];
  application_form_schema?: ApplicationFormSchema;
  status?: string;
  preview_token?: string;
  is_open?: boolean;
  tracks?: Track[];
  candidate_flow?: string[];
  email_templates?: ProgramEmailTemplates;
}

export interface ProgramPublicInfo {
  organization: Organization;
  program: Program;
}

export interface TrackDetailPublicResponse {
  organization: Organization;
  program: {
    id: string;
    slug: string;
    name: string;
    description: string;
    image_url?: string;
    open_date: string;
    end_date: string;
    is_open: boolean;
  };
  track: Track;
}

export interface ApplyRequest {
  track_slug?: string;
  track_id?: string;
  chosen_course?: string;
  first_name: string;
  last_name: string;
  full_name?: string;
  date_of_birth: string;
  phone: string;
  email: string;
  linkedin_url?: string;
  university: string;
  major: string;
  semester: string;
  referral_source: string;
  github_url?: string;
  resume_url?: string;
  profile_picture_url?: string;
  notes?: string;
  custom_responses?: Record<string, any>;
}

export interface ApplyResponse {
  applicant_id: string;
  stage: string;
  test_token?: string;
  ai_interview_invite_token?: string;
  next_step?: string;
  redirect_url?: string;
  message: string;
}

export interface CandidateStatusResponse {
  authenticated: boolean;
  email?: string;
  has_applied: boolean;
  applicant_id?: string;
  track_id?: string;
  track_slug?: string;
  track_name?: string;
  effective_flow: string[];
  current_step: string;
  completed_steps: string[];
  form_completed?: boolean;
  form_submitted?: boolean;
  test_token?: string;
  test_status?: string;
  test_passed?: boolean;
  test_completed?: boolean;
  interview_token?: string;
  ai_interview_invite_token?: string;
  interview_status?: string;
  redirect_url?: string;
  preview_token?: string;
}

export interface StartProgramResponse {
  applicant_id: string;
  current_step: string;
  test_token?: string;
  interview_token?: string;
  redirect_url: string;
  message: string;
}

export interface MCQOption {
  id: string;
  text: string;
}

export interface MCQQuestion {
  id?: string;
  program_id?: string;
  track_id?: string;
  category: string;
  question_text: string;
  options: MCQOption[];
  correct_option_id: string;
  explanation?: string;
  points: number;
}

export interface ClientQuestion {
  id: string;
  category: string;
  question_text: string;
  options: MCQOption[];
  points: number;
}

export interface TestSession {
  submission_id: string;
  candidate_email?: string;
  candidate_name?: string;
  program_name: string;
  track_name?: string;
  duration_minutes: number;
  passing_score?: number;
  question_count?: number;
  started_at: string;
  expires_at: string;
  remaining_seconds: number;
  status: 'pending' | 'in_progress' | 'completed' | 'expired';
  questions: ClientQuestion[];
  already_done?: boolean;
}

export interface AnswerInput {
  question_id: string;
  selected_option_id: string;
}

export interface SubmitTestResponse {
  total_score: number;
  passing_score: number;
  passed: boolean;
  status: string;
  ai_interview_invite_token?: string;
  ai_interview_expires_at?: string;
  next_step?: string;
  redirect_url?: string;
}

export interface TestResultResponse {
  submission_id: string;
  applicant_name: string;
  candidate_email?: string;
  program_name: string;
  org_slug?: string;
  program_slug?: string;
  track_name?: string;
  total_score: number;
  passing_score: number;
  passed: boolean;
  time_spent_seconds: number;
  status: string;
  ai_interview_invite_token?: string;
  ai_interview_expires_at?: string;
  next_step?: string;
  redirect_url?: string;
  preview_token?: string;
}

export interface ChatMessage {
  role: 'ai' | 'candidate' | 'system';
  message: string;
  timestamp: string;
}

export interface RubricCriterion {
  id: string;
  criterion: string;
  points: number;
}

export interface AIInterviewQuestionItem {
  id: number;
  theme: string;
  question: string;
  max_points: number;
  preparation_time_seconds?: number;
  response_time_seconds?: number;
  criteria: RubricCriterion[];
}

export interface AIInterviewRubric {
  name?: string;
  instructions?: string;
  total_points?: number;
  preparation_time_seconds: number;
  response_time_seconds: number;
  allow_rerecord: boolean;
  scoring_guideline: string;
  questions: AIInterviewQuestionItem[];
}

export interface CriterionScore {
  criterion_id?: string;
  criterion: string;
  score: number;
  max_points?: number;
  max_score?: number;
  feedback?: string;
  comment?: string;
}

export interface QuestionEvaluation {
  question_id: number;
  theme: string;
  score: number;
  max_points?: number;
  max_score?: number;
  feedback?: string;
  criteria?: CriterionScore[];
  criteria_scores?: CriterionScore[];
}

export interface EvaluationSummary {
  technical_acumen: number;
  communication: number;
  problem_solving: number;
  overall_score: number;
  key_strengths: string[];
  areas_for_growth: string[];
  recommendation: string;
  executive_summary: string;
  question_evaluations?: QuestionEvaluation[];
}

export interface AIInterviewSession {
  interview_id: string;
  applicant_name: string;
  applicant_email?: string;
  program_name: string;
  track_name?: string;
  status: 'invited' | 'in_progress' | 'completed' | 'expired';
  invitation_expires_at: string;
  retake_deadline?: string; // set when re-invited; the retake must start before it
  deadline_passed?: boolean;
  transcript: ChatMessage[];
  summary_evaluation?: EvaluationSummary;
  scorecard_score: number;
  recording_url?: string;
  recording_status?: string;
  rubric?: AIInterviewRubric;
}

export interface User {
  id: string;
  organization_id?: string;
  organization?: Organization;
  email: string;
  name: string;
  avatar_url?: string;
  role: 'superadmin' | 'org_admin' | 'reviewer' | 'mentor' | 'candidate';
  email_verified?: boolean;
}

export interface UpdateProfilePayload {
  name?: string;
  avatar_url?: string;
  password?: string;
  company_slug?: string;
  company_name?: string;
  company_logo_url?: string;
  company_contact_email?: string;
}

export interface AuthResponse {
  user?: User;
  csrf_token?: string;
  message?: string;
  requires_approval?: boolean;
  status?: string;
}

export interface CandidateRegistrationPayload {
  name: string;
  email: string;
  password: string;
  /** Honeypot, see HoneypotField */
  website?: string;
}

export interface RegistrationResponse {
  message: string;
  requires_activation?: boolean;
  requires_approval?: boolean;
  email?: string;
  status?: string;
  company?: Organization;
  user?: User;
  csrf_token?: string;
}

export interface CompanyRegistrationPayload {
  company_name: string;
  company_slug: string;
  contact_email: string;
  logo_url?: string;
  admin_name: string;
  admin_email: string;
  admin_password?: string;
  /** Honeypot, see HoneypotField */
  website?: string;
}

export interface PipelineConfigPayload {
  question_set_id?: string;
  enable_mcq: boolean;
  logic_test_duration_minutes: number;
  logic_test_passing_score: number;
  allow_retake: boolean;
  enable_ai_interview: boolean;
  ai_interview_instructions?: string;
  ai_interview_questions?: string[];
  candidate_flow?: string[];
}

export interface ApplicantListItem {
  id: string;
  full_name: string;
  first_name?: string;
  last_name?: string;
  date_of_birth?: string;
  email: string;
  phone: string;
  github_url?: string;
  linkedin_url?: string;
  resume_url?: string;
  university?: string;
  major?: string;
  semester?: string;
  referral_source?: string;
  custom_responses?: Record<string, any>;
  track_id?: string;
  track_name?: string;
  current_stage: string;
  mcq_score?: number;
  mcq_passed?: boolean;
  time_spent_seconds?: number;
  mcq_status?: string;
  mcq_started_at?: string;
  mcq_submitted_at?: string;
  ai_score?: number;
  ai_recommendation?: string;
  ai_status?: string;
  ai_recording_url?: string;
  ai_completed_at?: string;
  ai_technical_acumen?: number;
  ai_communication?: number;
  ai_problem_solving?: number;
  ai_key_strengths?: string[];
  ai_areas_for_growth?: string[];
  ai_executive_summary?: string;
  program_room_invited_at?: string | null;
  notes?: string;
  reviewer_mark?: number | null;
  reviewer_notes?: string;
  created_at: string;
}

export interface ItemizedQuestionAnswer {
  question_id: string;
  category: string;
  question_text: string;
  options: MCQOption[];
  selected_option_id: string;
  correct_option_id: string;
  is_correct: boolean;
  explanation: string;
  points_awarded: number;
}

export interface AIInterviewAttempt {
  id: string;
  started_at?: string;
  completed_at?: string;
  scorecard_score: number;
  recording_status: string;
  recording_url?: string;
  status: string;
  reason?: string;
  archived_at: string;
}

export interface ApplicantDetailResponse {
  applicant: {
    id: string;
    organization_id?: string;
    program_id?: string;
    email: string;
    full_name: string;
    first_name?: string;
    last_name?: string;
    date_of_birth?: string;
    phone?: string;
    github_url?: string;
    linkedin_url?: string;
    resume_url?: string;
    university?: string;
    major?: string;
    semester?: string;
    referral_source?: string;
    current_stage: string;
    notes?: string;
    reviewer_mark?: number | null;
    reviewer_notes?: string;
    custom_responses?: Record<string, any>;
    custom_field_labels?: Record<string, string>;
    program_room_invited_at?: string | null;
    created_at: string;
  };
  track?: {
    id: string;
    slug: string;
    name: string;
    description?: string;
  };
  submission?: {
    id: string;
    total_score: number;
    passed: boolean;
    time_spent_seconds: number;
    status: string;
    started_at: string;
    submitted_at: string;
    answers: ItemizedQuestionAnswer[];
  };
  ai_screen?: AIInterviewSession;
  /** Earlier AI interview takes, kept when an admin re-invited the candidate */
  ai_previous_attempts?: AIInterviewAttempt[];
}

export interface CandidateApplicationItem {
  applicant_id: string;
  email: string;
  full_name: string;
  current_stage: string;
  program_id: string;
  program_slug: string;
  program_name: string;
  track_id?: string;
  track_slug?: string;
  track_name?: string;
  organization_id: string;
  org_slug: string;
  org_name: string;
  org_logo_url?: string;
  test_token?: string;
  test_score: number;
  test_passed: boolean;
  test_status?: string;
  time_spent_seconds: number;
  interview_token?: string;
  interview_status?: string;
  interview_score: number;
  candidate_flow?: string[];
  next_step?: string;
  redirect_url?: string;
  form_submitted?: boolean;
  created_at: string;
}

export interface Invitation {
  id: string;
  email: string;
  role: 'org_admin' | 'reviewer' | 'mentor' | 'superadmin';
  organization_id?: string | null;
  organization_name?: string;
  program_id?: string | null;
  program_name?: string;
  program_slug?: string;
  status: 'pending' | 'accepted' | 'revoked' | 'expired';
  invited_by: string;
  expires_at: string;
  created_at: string;
}

export interface TeamMember {
  id: string;
  name: string;
  email: string;
  role: string;
  organization_id?: string | null;
  organization_name?: string;
  created_at: string;
}

export interface TeamResponse {
  members: TeamMember[];
  invitations: Invitation[];
}

export interface InviteAdminPayload {
  email: string;
  role: 'org_admin' | 'mentor' | 'superadmin';
  organization_id?: string;
  program_id?: string;
}

export interface InvitationDetails {
  id: string;
  email: string;
  role: string;
  organization_id?: string | null;
  organization_name?: string;
  program_id?: string | null;
  program_name?: string;
  program_slug?: string;
  inviter_name?: string;
  inviter_email?: string;
  status: string;
  expires_at: string;
  is_existing_user: boolean;
}

export interface AcceptInvitePayload {
  name?: string;
  password?: string;
}

export interface ProgramMentor {
  id: string;
  program_id: string;
  user_id: string;
  role_title: string;
  bio: string;
  assigned_at: string;
  user_name?: string;
  user_email?: string;
  user_avatar?: string;
  program_name?: string;
  program_slug?: string;
  organization_id?: string;
  organization_slug?: string;
  organization_name?: string;
}

export interface MentorProgramSummary {
  program_id: string;
  program_slug: string;
  program_name: string;
  description?: string;
  image_url?: string;
  organization_id: string;
  org_slug: string;
  org_name: string;
  role_title: string;
  fellow_count: number;
  track_count: number;
  open_date: string;
  end_date: string;
}

export interface MentorOverview {
  mentor_id: string;
  name: string;
  email: string;
  avatar_url: string;
  assigned_programs: MentorProgramSummary[];
  total_fellows: number;
  active_sessions: number;
}

export type SessionType =
  | 'live_lecture'
  | 'workshop'
  | 'mentorship_sync'
  | 'demo_day'
  | 'general'
  | '1_on_1'
  | 'group_sync';
export type AttendanceStatus = 'present' | 'late' | 'absent' | 'excused' | 'pending_validation';

export interface SessionAttendance {
  id: string;
  session_id: string;
  applicant_id: string;
  status: AttendanceStatus;
  checked_in_at?: string;
  marked_by?: string;
  notes?: string;
  proof_image_url?: string;
  created_at?: string;
  updated_at?: string;
  fellow_name?: string;
  fellow_email?: string;
  track_name?: string;
}

export interface ProgramSession {
  id: string;
  program_id: string;
  // Only on GET /sessions/{id}: the organization that runs the program
  organization_id?: string;
  // Recurring sessions: every date is its own session, linked by series_id
  series_id?: string;
  recurrence_rule?: string; // RRULE value, e.g. FREQ=WEEKLY;BYDAY=MO
  recurrence_timezone?: string;
  recurrence_description?: string; // e.g. "Weekly on Monday, 10 times"
  // Set when a mentor marks the session as ended in the workspace; feedback opens then
  ended_at?: string;
  ended_by_name?: string;
  track_id?: string;
  track_name?: string;
  title: string;
  description?: string;
  session_type: SessionType;
  start_time: string;
  end_time: string;
  meeting_url?: string;
  recording_url?: string;
  mentor_id?: string;
  mentor_name?: string;
  target_applicant_ids?: string[];
  google_calendar_event_id?: string;
  google_calendar_html_link?: string;
  created_at?: string;
  updated_at?: string;
  total_fellows?: number;
  present_count?: number;
  late_count?: number;
  absent_count?: number;
  excused_count?: number;
  pending_count?: number;
  attendance_rate?: number;
  fellow_attendance?: SessionAttendance;
  workspace_state?: any;
}

export interface FellowAttendanceSummary {
  applicant_id: string;
  full_name: string;
  email: string;
  track_name?: string;
  total_sessions: number;
  present_count: number;
  late_count: number;
  absent_count: number;
  excused_count: number;
  pending_count?: number;
  attendance_rate: number;
  status: 'Good' | 'Warning' | 'At Risk' | string;
}

export interface MentorAttendance {
  session_id: string;
  user_id: string;
  status: AttendanceStatus;
  notes?: string;
  mentor_name?: string;
  mentor_email?: string;
  role_title?: string;
  is_lead: boolean;
  recorded: boolean;
}

export interface MentorAttendanceSummary {
  user_id: string;
  full_name: string;
  email: string;
  role_title?: string;
  /** Sessions that have already started */
  total_sessions: number;
  led_count: number;
  present_count: number;
  late_count: number;
  absent_count: number;
  excused_count: number;
  attendance_rate: number;
  status: 'Good' | 'Warning' | 'At Risk' | string;
}

export interface CreateSessionPayload {
  title: string;
  description?: string;
  session_type: SessionType;
  start_time: string;
  end_time: string;
  meeting_url?: string;
  recording_url?: string;
  track_id?: string;
  mentor_id?: string;
  target_applicant_ids?: string[];
  sync_indonesian_calendar?: boolean;
  auto_generate_meeting?: boolean;
  send_calendar_invites?: boolean;
  recurrence_rule?: string; // empty: does not repeat
  time_zone?: string;
}

/** Which sessions of a repeating series an edit or delete applies to (as in Google Calendar). */
/** A program mentor a session can be given. hosts_meet: the session's Meet is created as them, so their joining starts auto-recording. */
export interface SessionMentor {
  user_id: string;
  user_name: string;
  user_email: string;
  role_title: string;
  hosts_meet: boolean;
}

/** How the sessions list is ordered: by start time, or sessions not over yet first. */
export type SessionSort = 'oldest' | 'newest' | 'upcoming';

export type RecurrenceScope = 'this' | 'following' | 'all';

export interface RecurrencePreview {
  recurrence_rule: string;
  description: string;
  count: number;
  first_start: string;
  last_start: string;
  skipped_holidays?: string[];
  open_ended: boolean;
  max_occurrences: number;
}

export type SavedSession = ProgramSession & { occurrences_created?: number; skipped_holidays?: string[] };

export interface BatchAttendanceUpdatePayload {
  attendances: Array<{
    applicant_id: string;
    status: AttendanceStatus;
    notes?: string;
  }>;
}

export type AssignmentStatus = 'published' | 'draft' | 'closed';
export type AssignmentSubmissionStatus = 'submitted' | 'graded' | 'resubmitted' | 'late';

export interface AssignmentSubmission {
  id: string;
  assignment_id: string;
  applicant_id: string;
  user_id?: string;
  file_url?: string;
  file_name?: string;
  file_size?: number;
  github_url?: string;
  notes?: string;
  submitted_at: string;
  status: AssignmentSubmissionStatus;
  score?: number;
  feedback?: string;
  graded_by?: string;
  grader_name?: string;
  graded_at?: string;
  created_at: string;
  updated_at: string;
  fellow_name?: string;
  fellow_email?: string;
  track_name?: string;
  university?: string;
}

export interface ProgramAssignment {
  id: string;
  program_id: string;
  track_id?: string;
  track_name?: string;
  creator_id?: string;
  creator_name?: string;
  title: string;
  description: string;
  due_date?: string;
  max_score: number;
  attachment_url?: string;
  attachment_name?: string;
  status: AssignmentStatus;
  target_applicant_ids?: string[];
  created_at: string;
  updated_at: string;
  total_submissions?: number;
  graded_count?: number;
  pending_count?: number;
  my_submission?: AssignmentSubmission;
}

export interface CreateAssignmentPayload {
  track_id?: string;
  title: string;
  description?: string;
  due_date?: string;
  max_score?: number;
  attachment_url?: string;
  attachment_name?: string;
  status?: AssignmentStatus;
  target_applicant_ids?: string[];
  /** Email the fellows given this assignment (on edits: only those newly added). Default true. */
  notify_fellows?: boolean;
}

export interface SubmitAssignmentPayload {
  file_url?: string;
  file_name?: string;
  file_size?: number;
  github_url?: string;
  notes?: string;
}

export interface GradeSubmissionPayload {
  score: number;
  feedback: string;
}

// ==================== Credentials & Open Badges ====================

export type BadgeType = 'member' | 'completion';
export type CertificateStatus = 'issued' | 'revoked';

export interface Badge {
  id: string;
  applicant_id: string;
  program_id: string;
  organization_id: string;
  badge_type: BadgeType;
  name: string;
  description: string;
  image_url: string;
  criteria_url: string;
  issued_at: string;
  revoked_at?: string | null;
  metadata?: Record<string, any>;
  created_at: string;
  updated_at: string;
  recipient_name?: string;
  recipient_email?: string;
  program_name?: string;
  organization_name?: string;
  assertion_url?: string;
  /** Open Badges 3.0 signed credential */
  credential_url?: string;
  verification_url?: string;
}

export interface Certificate {
  id: string;
  applicant_id: string;
  program_id: string;
  organization_id: string;
  certificate_number: string;
  title: string;
  recipient_name: string;
  recipient_email: string;
  program_name: string;
  track_name?: string;
  organization_name: string;
  issue_date: string;
  verification_code: string;
  status: CertificateStatus;
  email_sent_at?: string | null;
  metadata?: Record<string, any>;
  created_at: string;
  updated_at: string;
  verification_url?: string;
  linked_in_url?: string;
}

export interface PublicCertificateVerification {
  valid: boolean;
  status: string;
  certificate_number: string;
  recipient_name: string;
  program_name: string;
  track_name?: string;
  organization_name: string;
  issue_date: string;
  verification_code: string;
  verification_url: string;
  linked_in_url: string;
  badges: Badge[];
  certificate?: Certificate | null;
}

export interface PublicBadgeVerification {
  valid: boolean;
  badge_id: string;
  /** Present when the badge exists (including revoked badges) */
  badge?: Badge;
  assertion_url: string;
  badge_class_url: string;
  /** Open Badges 3.0 signed credential (W3C Verifiable Credential) */
  credential_url?: string;
  issuer_url: string;
}

export interface CandidateCredentialsResponse {
  badges: Badge[];
  certificate?: Certificate | null;
  candidate_name?: string;
  program_name?: string;
  track_name?: string;
}

export interface GenerateCertificatePayload {
  send_email?: boolean;
  /** Name printed on the certificate (defaults to the applicant's full name) */
  recipient_name?: string;
  /** Line above the recipient name; empty uses the default */
  intro_text?: string;
  /** Paragraph below the recipient name; empty uses the default */
  description_text?: string;
  /** Replaces the full signatory list; an empty list clears it */
  signatories?: CertificateSignatory[];
  /** Replaces the logos shown top right (PNG/JPEG/WebP data URLs); an empty list clears them */
  logos?: string[];
  /** Course dates printed in the description (YYYY-MM-DD); empty clears them */
  period_start?: string;
  period_end?: string;
}

/** Person signing the certificate (e.g. Program Director), stored in certificate metadata */
export interface CertificateSignatory {
  name: string;
  role: string;
  /** Printed after the role, e.g. "Program Director | Kulkul" */
  organization?: string;
  /** PNG/JPEG/WebP data URL */
  signature_image?: string;
}

export const CERTIFICATE_DEFAULT_INTRO_TEXT = 'This certificate is proudly presented to';
export const CERTIFICATE_DEFAULT_DESCRIPTION_TEXT =
  'In recognition of their hard work and dedication in successfully completing the';
export const CERTIFICATE_MAX_LOGOS = 6;

/** Custom certificate body text stored in metadata ('' when not customized) */
export function getCertificateText(cert?: Pick<Certificate, 'metadata'> | null): {
  intro_text: string;
  description_text: string;
} {
  const meta = cert?.metadata || {};
  return {
    intro_text: typeof meta.intro_text === 'string' ? meta.intro_text : '',
    description_text: typeof meta.description_text === 'string' ? meta.description_text : '',
  };
}

export function getCertificateSignatories(cert?: Pick<Certificate, 'metadata'> | null): CertificateSignatory[] {
  const list = cert?.metadata?.signatories;
  if (!Array.isArray(list)) return [];
  const str = (v: unknown) => (typeof v === 'string' ? v : '');
  return list
    .filter((s): s is Record<string, unknown> => !!s && typeof s === 'object')
    .map((s) => ({
      name: str(s.name),
      role: str(s.role),
      organization: str(s.organization),
      signature_image: str(s.signature_image),
    }))
    .filter((s) => s.name);
}

/** Logos and course dates stored in certificate metadata */
export function getCertificateDesign(cert?: Pick<Certificate, 'metadata'> | null): {
  logos: string[];
  period_start: string;
  period_end: string;
} {
  const meta = cert?.metadata || {};
  const str = (v: unknown) => (typeof v === 'string' ? v : '');
  const logos = Array.isArray(meta.logos) ? meta.logos.filter((l): l is string => typeof l === 'string' && !!l) : [];
  return { logos, period_start: str(meta.period_start), period_end: str(meta.period_end) };
}

/** "12 Jun - 1 Sep 2023", or "" unless both dates (YYYY-MM-DD) are set */
export function formatCertificatePeriod(start: string, end: string): string {
  const parse = (v: string) => {
    const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(v);
    return m ? new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3])) : null;
  };
  const s = parse(start);
  const e = parse(end);
  if (!s || !e) return '';
  // Fixed month names: locale formats differ between browsers ("Sep" vs "Sept")
  const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
  const dayMonth = (d: Date) => `${d.getDate()} ${months[d.getMonth()]}`;
  const full = (d: Date) => `${dayMonth(d)} ${d.getFullYear()}`;
  return s.getFullYear() === e.getFullYear() ? `${dayMonth(s)} - ${full(e)}` : `${full(s)} - ${full(e)}`;
}



// ---------------------------------------------------------------------
// GitHub contribution tracking
// ---------------------------------------------------------------------

export type GitHubSyncStatus = 'idle' | 'syncing' | 'success' | 'error';

export interface GitHubContributionCounts {
  commits: number;
  pull_requests: number;
  pull_requests_merged: number;
  issues: number;
  pr_comments: number;
  review_comments: number;
  issue_comments: number;
}

export interface ProgramGitHubRepo {
  id: string;
  program_id: string;
  owner: string;
  name: string;
  full_name: string;
  html_url: string;
  sync_status: GitHubSyncStatus;
  sync_error?: string;
  sync_truncated: boolean;
  sync_started_at?: string | null;
  last_synced_at?: string | null;
  created_at: string;
  updated_at: string;
}

export interface GitHubFellowActivity {
  applicant_id: string;
  full_name: string;
  email: string;
  github_url?: string;
  github_login?: string;
  totals: GitHubContributionCounts;
  /** Keyed by repository id */
  by_repo: Record<string, GitHubContributionCounts>;
}

export interface ProgramGitHubActivity {
  repos: ProgramGitHubRepo[];
  fellows: GitHubFellowActivity[];
  github_token_configured: boolean;
}

// Session feedback: fellows rate the mentor and the organizers, mentors rate each fellow and the organizers
export type FeedbackDirection = 'to_mentor' | 'to_fellow' | 'fellow_to_organizer' | 'mentor_to_organizer';

export interface FeedbackQuestion {
  key: string;
  label: string; // short metric name, e.g. "Activeness"
  question: string;
}

export interface FeedbackForm {
  direction: FeedbackDirection;
  title: string;
  questions: FeedbackQuestion[];
  comment_label: string;
}

export interface SessionFeedbackItem {
  applicant_id?: string;
  author_name?: string;
  author_role?: 'fellow' | 'mentor' | '';
  scores: Record<string, number>; // question key -> 1..5
  comment?: string;
  updated_at: string;
}

export interface FeedbackSummary {
  averages: Record<string, number>;
  count: number;
  items: SessionFeedbackItem[];
}

export interface SessionFeedbackFellowRow {
  applicant_id: string;
  fellow_name: string;
  fellow_email: string;
  feedback?: SessionFeedbackItem;
}

export interface SessionFeedback {
  viewer: 'fellow' | 'mentor' | 'admin';
  mentor_name?: string;
  feedback_open: boolean;
  fellow_count: number;
  forms: Record<FeedbackDirection, FeedbackForm>;
  mine: Partial<Record<FeedbackDirection, SessionFeedbackItem>>;
  /** Fellow: only the scores their mentor gave them */
  my_results?: SessionFeedbackItem;
  about_mentor?: FeedbackSummary;
  fellows?: SessionFeedbackFellowRow[];
  to_organizers_from_fellows?: FeedbackSummary;
  to_organizers_from_mentors?: FeedbackSummary;
}

/** A mentor's own check-in for a session (from the workspace) */
export interface MentorCheckInState {
  eligible: boolean; // the user is a mentor of this session
  recorded: boolean; // attendance exists (self check-in or set by an admin)
  status?: AttendanceStatus;
  recorded_at?: string;
  by_admin?: boolean;
  opens_at: string;
  closes_at: string;
  late_after: string;
  window_open: boolean;
  message?: string;
}
