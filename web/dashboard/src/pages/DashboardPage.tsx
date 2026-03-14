import { useEffect, useState, useCallback } from 'react';
import {
  Globe, Shield, Brain, Camera, ClipboardCheck,
  RefreshCw, AlertTriangle,
} from 'lucide-react';
import {
  BarChart, Bar, XAxis, YAxis, CartesianGrid, Cell,
} from 'recharts';
import { Card, CardContent, CardHeader, CardTitle, CardDescription } from '@/components/ui/card';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Skeleton } from '@/components/ui/skeleton';
import { Separator } from '@/components/ui/separator';
import {
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
  fmtNum,
  type ChartConfig,
} from '@/components/ui/chart';
import { cn } from '@/lib/utils';

// ─── Types ────────────────────────────────────────────────────────────────────

interface ClickhouseCounts {
  raw: number;
  hard_iocs: number;
  llm_extracted: number;
  screenshots: number;
  hitl_reviews: number;
}

interface Stats {
  clickhouse: ClickhouseCounts;
  queues: Record<string, number | null>;
  retries: Record<string, number | null>;
  dedup: Record<string, number | null>;
}

// ─── Sub-components ───────────────────────────────────────────────────────────

function queueVariant(n: number | null): 'success' | 'warning' | 'destructive' | 'secondary' {
  if (n === null) return 'secondary';
  if (n === 0) return 'success';
  if (n < 50) return 'warning';
  return 'destructive';
}

// Stage colors consistent across funnel, queue charts, queue detail, and KPI cards
const STAGE_COLORS = {
  crawl:      { hsl: 'hsl(217 91% 60%)',  text: 'text-blue-400',    dot: 'bg-blue-400' },
  extract:    { hsl: 'hsl(0 72% 58%)',    text: 'text-red-400',     dot: 'bg-red-400' },
  llm:        { hsl: 'hsl(271 81% 65%)',  text: 'text-purple-400',  dot: 'bg-purple-400' },
  screenshot: { hsl: 'hsl(152 60% 52%)',  text: 'text-emerald-400', dot: 'bg-emerald-400' },
  reviewed:   { hsl: 'hsl(45 93% 55%)',   text: 'text-yellow-400',  dot: 'bg-yellow-400' },
};

const KPI_CARDS = [
  { key: 'raw' as const,           label: 'Crawled Pages',  sub: 'raw store',        icon: Globe,         color: STAGE_COLORS.crawl.text,      glow: 'shadow-blue-900/30',    hsl: STAGE_COLORS.crawl.hsl },
  { key: 'hard_iocs' as const,     label: 'Hard IOCs',      sub: 'regex extracts',   icon: Shield,        color: STAGE_COLORS.extract.text,    glow: 'shadow-red-900/30',     hsl: STAGE_COLORS.extract.hsl },
  { key: 'llm_extracted' as const, label: 'LLM Processed',  sub: 'intelligence',     icon: Brain,         color: STAGE_COLORS.llm.text,        glow: 'shadow-purple-900/30',  hsl: STAGE_COLORS.llm.hsl },
  { key: 'screenshots' as const,   label: 'Screenshots',    sub: 'captured',         icon: Camera,        color: STAGE_COLORS.screenshot.text, glow: 'shadow-emerald-900/30', hsl: STAGE_COLORS.screenshot.hsl },
  { key: 'hitl_reviews' as const,  label: 'Reviews',        sub: 'analyst reviewed', icon: ClipboardCheck,color: STAGE_COLORS.reviewed.text,   glow: 'shadow-yellow-900/30',  hsl: STAGE_COLORS.reviewed.hsl },
];

const PIPELINE_STAGES = [
  { key: 'urls_to_crawl',     label: 'Crawl',      color: STAGE_COLORS.crawl },
  { key: 'files_to_extract',  label: 'Extract',    color: STAGE_COLORS.extract },
  { key: 'raw_to_llm',        label: 'LLM',        color: STAGE_COLORS.llm },
  { key: 'llm_to_screenshot', label: 'Screenshot', color: STAGE_COLORS.screenshot },
];

const DEDUP_KEYS = [
  { key: 'crawled_urls',          label: 'crawled_urls' },
  { key: 'crawled_content_hash',  label: 'crawled_content_hash' },
  { key: 'extract_queued',        label: 'extract_queued' },
  { key: 'llm_queued',            label: 'llm_queued' },
  { key: 'llm_processed',         label: 'llm_processed' },
  { key: 'screenshot_queued',     label: 'screenshot_queued' },
  { key: 'screenshot_processed',  label: 'screenshot_processed' },
];

const queueChartConfig: ChartConfig = {
  queue: { label: 'Queue depth', color: 'hsl(217 91% 60%)' },
  retry: { label: 'Retry',       color: 'hsl(25 95% 55%)' },
};

const funnelChartConfig: ChartConfig = {
  value: { label: 'Records', color: STAGE_COLORS.crawl.hsl },
};

// ─── Main component ───────────────────────────────────────────────────────────

interface Props {
  onNavigateToHitl: () => void;
}

export default function DashboardPage({ onNavigateToHitl }: Props) {
  const [stats, setStats] = useState<Stats | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [lastRefreshed, setLastRefreshed] = useState<Date | null>(null);

  const fetchStats = useCallback(async () => {
    try {
      const res = await fetch('/api/stats');
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      setStats(await res.json());
      setLastRefreshed(new Date());
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : 'fetch failed');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    fetchStats();
    const id = setInterval(fetchStats, 10_000);
    return () => clearInterval(id);
  }, [fetchStats]);

  // Derived chart data
  const queueData = PIPELINE_STAGES.map(({ key, label }) => ({
    label,
    queue: stats?.queues?.[key] ?? 0,
    retry: stats?.retries?.[key] ?? 0,
  }));

  const funnelData = [
    { label: 'Crawled',     value: stats?.clickhouse?.raw ?? 0,            color: STAGE_COLORS.crawl.hsl },
    { label: 'Hard IOCs',   value: stats?.clickhouse?.hard_iocs ?? 0,       color: STAGE_COLORS.extract.hsl },
    { label: 'LLM',         value: stats?.clickhouse?.llm_extracted ?? 0,   color: STAGE_COLORS.llm.hsl },
    { label: 'Screenshots', value: stats?.clickhouse?.screenshots ?? 0,     color: STAGE_COLORS.screenshot.hsl },
    { label: 'Reviewed',    value: stats?.clickhouse?.hitl_reviews ?? 0,    color: STAGE_COLORS.reviewed.hsl },
  ];

  const isLoading = loading && !stats;

  return (
    <div className="space-y-6">

      {/* ── Header ── */}
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <p className="text-muted-foreground text-sm mt-0.5">
            {lastRefreshed && (
              <span className="ml-2 opacity-60">{lastRefreshed.toLocaleTimeString()}</span>
            )}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Button variant="outline" size="sm" onClick={fetchStats} disabled={loading}>
            <RefreshCw className={cn('h-4 w-4 mr-2', loading && 'animate-spin')} />
            Refresh
          </Button>
        </div>
      </div>

      {error && (
        <div className="flex items-center gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-4 py-3 text-sm text-destructive">
          <AlertTriangle className="h-4 w-4 shrink-0" />
          {error}
        </div>
      )}

      {/* ── KPI Cards ── */}
      <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-5 gap-3">
        {KPI_CARDS.map(({ key, label, sub, icon: Icon, color, glow }) => (
          <Card key={key} className={cn('bg-card/60 border-border/60 shadow-lg', glow)}>
            <CardContent className="p-4 pt-3 space-y-1">
              <div className="flex items-center justify-between">
                <span className="text-xs font-medium text-muted-foreground">{label}</span>
                <Icon className={cn('h-4 w-4', color)} />
              </div>
              {isLoading ? (
                <Skeleton className="h-9 w-24" />
              ) : (
                <div className={cn('text-3xl font-mono font-bold tabular-nums tracking-tight', color)}>
                  {fmtNum(stats?.clickhouse?.[key] ?? 0)}
                </div>
              )}
              <div className="text-[11px] text-muted-foreground/70">{sub}</div>
            </CardContent>
          </Card>
        ))}
      </div>

      {/* ── Charts row ── */}
      <div className="grid grid-cols-1 lg:grid-cols-5 gap-4">

        {/* Pipeline funnel */}
        <Card className="lg:col-span-2 bg-card/60 border-border/60">
          <CardHeader className="pb-1 pt-4 px-5">
            <CardTitle className="text-sm font-semibold">Pipeline Funnel</CardTitle>
            <CardDescription className="text-xs">Records stored per stage</CardDescription>
          </CardHeader>
          <CardContent className="px-2 pb-4">
            {isLoading ? (
              <Skeleton className="h-[220px] w-full" />
            ) : (
              <ChartContainer config={funnelChartConfig} className="h-[220px]">
                <BarChart data={funnelData} layout="vertical" margin={{ left: 8, right: 24, top: 4, bottom: 4 }}>
                  <CartesianGrid horizontal={false} stroke="hsl(var(--border) / 0.4)" />
                  <XAxis
                    type="number"
                    tickFormatter={fmtNum}
                    tick={{ fontSize: 10 }}
                    tickLine={false}
                    axisLine={false}
                  />
                  <YAxis
                    type="category"
                    dataKey="label"
                    tick={{ fontSize: 11 }}
                    tickLine={false}
                    axisLine={false}
                    width={72}
                  />
                  <ChartTooltip content={<ChartTooltipContent hideLabel />} />
                  <Bar dataKey="value" radius={[0, 4, 4, 0]}>
                    {funnelData.map((entry, i) => (
                      <Cell key={i} fill={entry.color} />
                    ))}
                  </Bar>
                </BarChart>
              </ChartContainer>
            )}
          </CardContent>
        </Card>

        {/* Queue pressure */}
        <Card className="lg:col-span-3 bg-card/60 border-border/60">
          <CardHeader className="pb-1 pt-4 px-5">
            <CardTitle className="text-sm font-semibold">Queue Pressure</CardTitle>
            <CardDescription className="text-xs">Active queue depth vs retry backlog per stage</CardDescription>
          </CardHeader>
          <CardContent className="px-2 pb-4">
            {isLoading ? (
              <Skeleton className="h-[220px] w-full" />
            ) : (
              <ChartContainer config={queueChartConfig} className="h-[220px]">
                <BarChart data={queueData} margin={{ left: 8, right: 16, top: 4, bottom: 4 }} barCategoryGap="30%">
                  <CartesianGrid vertical={false} stroke="hsl(var(--border) / 0.4)" />
                  <XAxis
                    dataKey="label"
                    tick={{ fontSize: 11 }}
                    tickLine={false}
                    axisLine={false}
                  />
                  <YAxis
                    tickFormatter={fmtNum}
                    tick={{ fontSize: 10 }}
                    tickLine={false}
                    axisLine={false}
                    width={48}
                  />
                  <ChartTooltip content={<ChartTooltipContent />} />
                  <Bar dataKey="queue" fill="var(--color-queue)" radius={[3, 3, 0, 0]} maxBarSize={40} />
                  <Bar dataKey="retry" fill="var(--color-retry)" radius={[3, 3, 0, 0]} maxBarSize={40} />
                </BarChart>
              </ChartContainer>
            )}
          </CardContent>
        </Card>
      </div>

      {/* ── Dedup sets ── */}
      <div>
        <div className="flex items-center gap-3 mb-3">
          <h3 className="text-xs font-semibold text-muted-foreground uppercase tracking-wider">Dedup Sets</h3>
          <Separator className="flex-1 bg-border/40" />
        </div>
        <div className="grid grid-cols-2 sm:grid-cols-4 lg:grid-cols-7 gap-2">
          {DEDUP_KEYS.map(({ key, label }) => {
            const n = stats?.dedup?.[key] ?? null;
            return (
              <Card key={key} className="bg-card/40 border-border/50 hover:bg-card/70 transition-colors">
                <CardContent className="p-3 space-y-1">
                  <div className="text-[10px] font-mono text-muted-foreground/80 truncate">{label}</div>
                  {isLoading ? (
                    <Skeleton className="h-6 w-14" />
                  ) : (
                    <div className="text-lg font-mono font-semibold tabular-nums text-foreground">
                      {n === null ? '-' : fmtNum(n)}
                    </div>
                  )}
                </CardContent>
              </Card>
            );
          })}
        </div>
      </div>

      {/* ── Queue detail table ── */}
      <div>
        <div className="flex items-center gap-3 mb-3">
          <h3 className="text-xs font-semibold text-muted-foreground uppercase tracking-wider">Queue Detail</h3>
          <Separator className="flex-1 bg-border/40" />
        </div>
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
          {/* Active */}
          <Card className="bg-card/60 border-border/60">
            <CardHeader className="pb-1 pt-3 px-4">
              <CardTitle className="text-xs font-semibold text-muted-foreground uppercase tracking-wider">Active</CardTitle>
            </CardHeader>
            <CardContent className="px-4 pb-3 space-y-1">
              {PIPELINE_STAGES.map(({ key, label, color }) => {
                const n = stats?.queues?.[key] ?? null;
                return (
                  <div key={key} className="flex items-center justify-between py-1">
                    <div className="flex items-center gap-2">
                      <span className={cn('h-2 w-2 rounded-full shrink-0', color.dot)} />
                      <span className="text-xs font-mono text-muted-foreground">{label}</span>
                    </div>
                    {isLoading ? <Skeleton className="h-5 w-12" /> : (
                      <Badge variant={queueVariant(n)} className="font-mono tabular-nums">{n === null ? 'N/A' : fmtNum(n)}</Badge>
                    )}
                  </div>
                );
              })}
            </CardContent>
          </Card>
          {/* Retry */}
          <Card className="bg-card/60 border-border/60">
            <CardHeader className="pb-1 pt-3 px-4">
              <CardTitle className="text-xs font-semibold text-muted-foreground uppercase tracking-wider">Retry</CardTitle>
            </CardHeader>
            <CardContent className="px-4 pb-3 space-y-1">
              {PIPELINE_STAGES.map(({ key, label, color }) => {
                const n = stats?.retries?.[key] ?? null;
                return (
                  <div key={key} className="flex items-center justify-between py-1">
                    <div className="flex items-center gap-2">
                      <span className={cn('h-2 w-2 rounded-full shrink-0', color.dot)} />
                      <span className="text-xs font-mono text-muted-foreground">{label}</span>
                    </div>
                    {isLoading ? <Skeleton className="h-5 w-12" /> : (
                      <Badge variant={queueVariant(n)} className="font-mono tabular-nums">{n === null ? 'N/A' : fmtNum(n)}</Badge>
                    )}
                  </div>
                );
              })}
            </CardContent>
          </Card>
        </div>
      </div>

    </div>
  );
}
