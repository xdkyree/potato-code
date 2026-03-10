import * as React from 'react';
import { ResponsiveContainer, Tooltip, type TooltipProps } from 'recharts';
import { cn } from '@/lib/utils';

// ─── Types ────────────────────────────────────────────────────────────────────

export type ChartConfig = {
  [key: string]: {
    label: string;
    color?: string;
  };
};

interface ChartContextValue {
  config: ChartConfig;
}

// ─── Context ──────────────────────────────────────────────────────────────────

const ChartContext = React.createContext<ChartContextValue>({ config: {} });

export function useChart() {
  return React.useContext(ChartContext);
}

// ─── ChartStyle (injects CSS vars per chart id) ───────────────────────────────

function ChartStyle({ id, config }: { id: string; config: ChartConfig }) {
  const vars = Object.entries(config)
    .filter(([, c]) => c.color)
    .map(([k, c]) => `  --color-${k}: ${c.color};`)
    .join('\n');
  if (!vars) return null;
  return (
    <style
      dangerouslySetInnerHTML={{
        __html: `[data-chart="${id}"] {\n${vars}\n}`,
      }}
    />
  );
}

// ─── ChartContainer ───────────────────────────────────────────────────────────

export const ChartContainer = React.forwardRef<
  HTMLDivElement,
  React.HTMLAttributes<HTMLDivElement> & {
    config: ChartConfig;
    children: React.ComponentProps<typeof ResponsiveContainer>['children'];
  }
>(({ id, className, children, config, ...props }, ref) => {
  const uid = React.useId().replace(/:/g, '');
  const chartId = `chart-${id ?? uid}`;

  return (
    <ChartContext.Provider value={{ config }}>
      <div
        ref={ref}
        data-chart={chartId}
        className={cn('flex justify-center text-xs [&_.recharts-cartesian-axis-tick_text]:fill-muted-foreground [&_.recharts-cartesian-grid_line[stroke="#ccc"]]:stroke-border/50 [&_.recharts-curve.recharts-tooltip-cursor]:stroke-border [&_.recharts-polar-grid_[stroke="#ccc"]]:stroke-border [&_.recharts-radial-bar-background-sector]:fill-muted [&_.recharts-rectangle.recharts-tooltip-cursor]:fill-muted/50 [&_.recharts-reference-line_[stroke="#ccc"]]:stroke-border [&_.recharts-sector[stroke="#fff"]]:stroke-transparent [&_.recharts-sector]:outline-none [&_.recharts-surface]:outline-none', className)}
        {...props}
      >
        <ChartStyle id={chartId} config={config} />
        <ResponsiveContainer width="100%" height="100%">
          {children}
        </ResponsiveContainer>
      </div>
    </ChartContext.Provider>
  );
});
ChartContainer.displayName = 'ChartContainer';

// ─── ChartTooltip ─────────────────────────────────────────────────────────────

export const ChartTooltip = Tooltip;

export const ChartTooltipContent = React.forwardRef<
  HTMLDivElement,
  TooltipProps<number, string> & {
    hideLabel?: boolean;
    className?: string;
  }
>(({ active, payload, label, hideLabel = false, className }, ref) => {
  const { config } = useChart();
  if (!active || !payload?.length) return null;

  return (
    <div
      ref={ref}
      className={cn(
        'grid min-w-[9rem] gap-1.5 rounded-lg border border-border/50 bg-background/95 px-2.5 py-1.5 text-xs shadow-xl backdrop-blur-sm',
        className,
      )}
    >
      {!hideLabel && label && <div className="font-medium text-foreground">{label}</div>}
      <div className="grid gap-1">
        {payload.map((item, i) => {
          const key = item.dataKey as string;
          const cfg = config[key];
          const color = (item as { fill?: string; stroke?: string }).fill ?? (item as { fill?: string; stroke?: string }).stroke ?? cfg?.color;
          return (
            <div key={i} className="flex items-center gap-2">
              <span
                className="h-2 w-2 shrink-0 rounded-[2px]"
                style={{ background: color }}
              />
              <span className="text-muted-foreground">{cfg?.label ?? key}</span>
              <span className="ml-auto font-mono font-medium tabular-nums text-foreground">
                {fmtNum(typeof item.value === 'number' ? item.value : 0)}
              </span>
            </div>
          );
        })}
      </div>
    </div>
  );
});
ChartTooltipContent.displayName = 'ChartTooltipContent';

// ─── Helpers ──────────────────────────────────────────────────────────────────

export function fmtNum(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}K`;
  return n.toString();
}
