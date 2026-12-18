import type { BotCheck } from '@/hooks/useBotCheck';

/**
 * Where Cloudflare Turnstile runs. People normally see nothing; Cloudflare shows a small box only
 * when it needs a click.
 */
export function BotCheckWidget({ check }: { check: BotCheck }) {
  return (
    <div>
      <div ref={check.setElement} />
      {check.failed && (
        <p className="text-xs text-red-600 mt-1">
          The bot check couldn't run. Refresh the page, or turn off a blocker for challenges.cloudflare.com.
        </p>
      )}
    </div>
  );
}
