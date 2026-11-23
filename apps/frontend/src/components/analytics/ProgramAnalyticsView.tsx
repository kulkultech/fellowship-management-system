import React, { useEffect } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Loader2, RefreshCw } from 'lucide-react';
import { analyticsService, type ProgramAnalytics } from '@/services/analyticsService';
import { trackEvent } from '@/lib/analytics';

interface ProgramAnalyticsViewProps {
  programId: string;
}

// Applicant stages in pipeline order, with the names admins see elsewhere
const STAGES: { key: string; label: string }[] = [
  { key: 'applied', label: 'Applied' },
  { key: 'registered', label: 'Registered' },
  { key: 'test_in_progress', label: 'MCQ in progress' },
  { key: 'test_completed', label: 'MCQ passed' },
  { key: 'test_failed', label: 'MCQ failed' },
  { key: 'ai_interview_invited', label: 'AI interview invited' },
  { key: 'ai_interview_completed', label: 'AI interview done' },
  { key: 'approved_for_live', label: 'Accepted' },
  { key: 'completed', label: 'Completed' },
  { key: 'rejected', label: 'Rejected' },
];

const LANGUAGE_NAMES: Record<string, string> = {
  javascript: 'JavaScript',
  typescript: 'TypeScript',
  python: 'Python',
  java: 'Java',
  go: 'Go',
  rust: 'Rust',
  c: 'C',
  cpp: 'C++',
  csharp: 'C#',
  kotlin: 'Kotlin',
  html: 'HTML',
  css: 'CSS',
  php: 'PHP',
  ruby: 'Ruby',
  sql: 'SQL',
};

const percent = (v: number | null) => (v === null ? '–' : `${v}%`);
const rating = (v: number | null) => (v === null ? '–' : `${v.toFixed(1)} / 5`);

const Stat: React.FC<{ label: string; value: React.ReactNode; hint?: React.ReactNode }> = ({ label, value, hint }) => (
  <div className="panel-muted space-y-1">
    <div className="stat-label">{label}</div>
    <div className="stat-value">{value}</div>
    {hint && <div className="meta-text">{hint}</div>}
  </div>
);

/** A labelled horizontal bar: value against the largest value in its list. */
const BarRow: React.FC<{ label: string; value: number; max: number; suffix?: string }> = ({ label, value, max, suffix }) => (
  <div className="grid grid-cols-[minmax(0,10rem)_1fr_auto] items-center gap-3 text-xs">
    <span className="truncate text-slate-600 font-semibold" title={label}>
      {label}
    </span>
    <div className="h-2 rounded-full bg-slate-100 overflow-hidden">
      <div
        className="h-full rounded-full bg-kulkul-purple"
        style={{ width: `${max > 0 ? Math.max((value / max) * 100, value > 0 ? 2 : 0) : 0}%` }}
      />
    </div>
    <span className="font-extrabold text-slate-900 tabular-nums text-right min-w-[2.5rem]">
      {value}
      {suffix}
    </span>
  </div>
);

const Section: React.FC<{ title: string; subtitle: string; children: React.ReactNode }> = ({ title, subtitle, children }) => (
  <div className="content-card space-y-5">
    <div className="section-header">
      <div>
        <h3 className="section-title">{title}</h3>
        <p className="section-subtitle">{subtitle}</p>
      </div>
    </div>
    {children}
  </div>
);

const Empty: React.FC<{ children: React.ReactNode }> = ({ children }) => <p className="meta-text">{children}</p>;

export const ProgramAnalyticsView: React.FC<ProgramAnalyticsViewProps> = ({ programId }) => {
  const { data, isLoading, isError, refetch, isFetching } = useQuery<ProgramAnalytics>({
    queryKey: ['program-analytics', programId],
    queryFn: () => analyticsService.getProgramAnalytics(programId),
    staleTime: 60_000,
  });

  useEffect(() => {
    trackEvent('analytics_viewed', { program_id: programId });
  }, [programId]);

  if (isLoading) {
    return (
      <div className="content-card p-12 flex items-center justify-center gap-2 text-xs text-slate-500">
        <Loader2 className="w-4 h-4 animate-spin" />
        <span>Loading analytics…</span>
      </div>
    );
  }

  if (isError || !data) {
    return (
      <div className="content-card p-12 text-center space-y-3">
        <p className="text-xs text-slate-500">Could not load analytics for this program.</p>
        <button type="button" onClick={() => refetch()} className="btn btn-sm btn-outline">
          Try Again
        </button>
      </div>
    );
  }

  const { applications, mcq, ai_interview: ai, sessions, workspace, assignments } = data;
  const stageRows = [
    ...STAGES.filter((s) => applications.by_stage[s.key]),
    ...Object.keys(applications.by_stage)
      .filter((k) => !STAGES.some((s) => s.key === k))
      .map((k) => ({ key: k, label: k.replace(/_/g, ' ') })),
  ];
  const maxStage = Math.max(0, ...stageRows.map((s) => applications.by_stage[s.key]));
  const maxLanguage = Math.max(0, ...workspace.by_language.map((l) => l.runs));

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-xs text-slate-600">
          {data.fellows} {data.fellows === 1 ? 'fellow' : 'fellows'} in the program · {applications.total}{' '}
          {applications.total === 1 ? 'applicant' : 'applicants'} in total
        </p>
        <button type="button" onClick={() => refetch()} disabled={isFetching} className="btn btn-sm btn-outline">
          <RefreshCw className={`w-3.5 h-3.5 ${isFetching ? 'animate-spin' : ''}`} />
          Refresh
        </button>
      </div>

      <Section title="Applications" subtitle="Where every applicant is in the pipeline right now">
        {stageRows.length === 0 ? (
          <Empty>No applications yet.</Empty>
        ) : (
          <div className="space-y-2.5">
            {stageRows.map((s) => (
              <BarRow key={s.key} label={s.label} value={applications.by_stage[s.key]} max={maxStage} />
            ))}
          </div>
        )}
      </Section>

      <Section title="MCQ test" subtitle="The timed multiple-choice and logic test">
        <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
          <Stat label="Started" value={mcq.started} />
          <Stat label="Submitted" value={mcq.completed} hint={`${mcq.passed} passed`} />
          <Stat label="Pass rate" value={percent(mcq.pass_rate)} hint="of submitted tests" />
          <Stat
            label="Average score"
            value={percent(mcq.avg_score)}
            hint={
              mcq.avg_minutes === null
                ? undefined
                : mcq.avg_minutes < 1
                ? 'under a minute on average'
                : `${mcq.avg_minutes} min on average`
            }
          />
        </div>
        <div className="space-y-2">
          <h4 className="card-title">Hardest questions</h4>
          {mcq.hardest_questions.length === 0 ? (
            <Empty>Shown once a question has been answered at least 3 times.</Empty>
          ) : (
            <div className="data-table-wrap">
              <table className="data-table">
                <thead>
                  <tr>
                    <th>Question</th>
                    <th className="text-right">Answered</th>
                    <th className="text-right">Correct</th>
                  </tr>
                </thead>
                <tbody>
                  {mcq.hardest_questions.map((q) => (
                    <tr key={q.question_id}>
                      <td className="cell-primary max-w-md">
                        <span className="line-clamp-2">{q.text || 'Deleted question'}</span>
                      </td>
                      <td className="text-right tabular-nums">{q.answered}</td>
                      <td className="text-right tabular-nums font-bold text-slate-900">{q.correct_rate}%</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      </Section>

      <Section title="AI interview" subtitle="Recorded answers, transcribed and scored by AI">
        <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
          <Stat label="Invited" value={ai.invited} hint={ai.expired ? `${ai.expired} expired` : undefined} />
          <Stat label="Started" value={ai.started} />
          <Stat label="Completed" value={ai.completed} hint={`${percent(ai.completion_rate)} of invited`} />
          <Stat
            label="Average score"
            value={ai.avg_score === null ? '–' : ai.avg_score}
            hint={ai.retakes ? `${ai.retakes} ${ai.retakes === 1 ? 'retake' : 'retakes'}` : undefined}
          />
        </div>
      </Section>

      <Section title="Sessions and attendance" subtitle="Live classes, attendance and what fellows thought of them">
        <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
          <Stat label="Sessions held" value={sessions.held} hint={`${sessions.upcoming} upcoming`} />
          <Stat
            label="Average attendance"
            value={percent(sessions.avg_attendance_rate)}
            hint={
              sessions.avg_attendance_rate !== null ? (
                <>
                  {sessions.good} good · <span className="text-amber-700">{sessions.warning} warning</span> ·{' '}
                  <span className="text-rose-700">{sessions.at_risk} at risk</span>
                </>
              ) : undefined
            }
          />
          <Stat label="Mentor rating" value={rating(sessions.mentor_rating)} hint="from fellows' feedback" />
          <Stat
            label="Organizer rating"
            value={rating(sessions.organizer_rating)}
            hint={`${sessions.feedback_responses} feedback ${sessions.feedback_responses === 1 ? 'form' : 'forms'}`}
          />
        </div>
      </Section>

      <Section title="Workspace" subtitle="The live workspace: who opened it and the code they ran">
        <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
          <Stat label="Sessions used" value={workspace.sessions_used} hint="workspace opened at least once" />
          <Stat label="Fellows joined" value={workspace.fellows_joined} hint={`of ${data.fellows}`} />
          <Stat label="Code runs" value={workspace.code_runs} hint={`by ${workspace.fellows_ran_code} fellows`} />
          <Stat
            label="Runs with errors"
            value={percent(workspace.error_rate)}
            hint={workspace.failed_runs ? `${workspace.failed_runs} runs` : undefined}
          />
        </div>
        <div className="grid grid-cols-1 2xl:grid-cols-2 gap-6">
          <div className="space-y-2.5">
            <h4 className="card-title">Runs by language</h4>
            {workspace.by_language.length === 0 ? (
              <Empty>No code has been run yet.</Empty>
            ) : (
              workspace.by_language.map((l) => (
                <BarRow
                  key={l.language}
                  label={LANGUAGE_NAMES[l.language] || l.language}
                  value={l.runs}
                  max={maxLanguage}
                />
              ))
            )}
          </div>
          <div className="space-y-2">
            <h4 className="card-title">Recent sessions</h4>
            {workspace.recent_sessions.length === 0 ? (
              <Empty>No sessions held yet.</Empty>
            ) : (
              <div className="data-table-wrap">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>Session</th>
                      <th className="text-right">People</th>
                      <th className="text-right">Code runs</th>
                    </tr>
                  </thead>
                  <tbody>
                    {workspace.recent_sessions.map((s) => (
                      <tr key={s.session_id}>
                        <td>
                          <div className="cell-primary truncate max-w-[16rem]">{s.title}</div>
                          <div className="cell-secondary">
                            {new Date(s.start_time).toLocaleDateString(undefined, {
                              day: 'numeric',
                              month: 'short',
                              year: 'numeric',
                            })}
                          </div>
                        </td>
                        <td className="text-right tabular-nums">{s.people}</td>
                        <td className="text-right tabular-nums">{s.code_runs}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        </div>
        <p className="meta-text">Workspace numbers count from 23 Nov 2026, when FellowHire started recording them.</p>
      </Section>

      <Section title="Assignments" subtitle="Work handed in and graded">
        <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
          <Stat label="Assignments" value={assignments.published} />
          <Stat
            label="Submitted"
            value={assignments.submitted}
            hint={`${percent(assignments.submission_rate)} of ${assignments.expected} expected`}
          />
          <Stat label="Late" value={assignments.late} />
          <Stat
            label="Average grade"
            value={percent(assignments.avg_score)}
            hint={`${assignments.graded} graded`}
          />
        </div>
      </Section>
    </div>
  );
};
