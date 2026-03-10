import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ArrowLeft, AlertCircle, ChevronLeft, ChevronRight,
  ZoomIn, ZoomOut, RotateCcw, Maximize2, Search, SlidersHorizontal,
  ExternalLink, Copy, Check, CheckCircle2, Circle, Loader2, Send,
  ChevronsUpDown,
} from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Separator } from '@/components/ui/separator';
import { Skeleton } from '@/components/ui/skeleton';
import { cn } from '@/lib/utils';

// ─── Types ────────────────────────────────────────────────────────────────────

type Item = {
  url: string;
  extracted_at: string;
  chunk_index: number;
  item_type: string;
  title: string;
  vendor: string;
  price: string;
  description: string;
  confidence: number;
  screenshot_bytes: number;
  reviewed_at: string;
  label: string;
  verified_title: string;
  verified_item_type: string;
  verified_vendor: string;
  verified_price: string;
  verified_description: string;
  note: string;
};

// ─── Constants ────────────────────────────────────────────────────────────────

const LABELS = ['Botnet', 'DDoS', 'Market', 'Leak', 'Ransomware', 'Malware', 'Other'] as const;
type Label = (typeof LABELS)[number];

const LABEL_STYLE: Record<Label, string> = {
  Botnet:     'border-red-700/60 bg-red-950/50 text-red-300',
  DDoS:       'border-orange-700/60 bg-orange-950/50 text-orange-300',
  Market:     'border-blue-700/60 bg-blue-950/50 text-blue-300',
  Leak:       'border-yellow-700/60 bg-yellow-950/50 text-yellow-300',
  Ransomware: 'border-rose-700/60 bg-rose-950/50 text-rose-300',
  Malware:    'border-purple-700/60 bg-purple-950/50 text-purple-300',
  Other:      'border-border/60 bg-muted/50 text-muted-foreground',
};

const LABEL_ACTIVE: Record<Label, string> = {
  Botnet:     'border-red-500 bg-red-900/70 text-red-200 ring-1 ring-red-500/40',
  DDoS:       'border-orange-500 bg-orange-900/70 text-orange-200 ring-1 ring-orange-500/40',
  Market:     'border-blue-500 bg-blue-900/70 text-blue-200 ring-1 ring-blue-500/40',
  Leak:       'border-yellow-500 bg-yellow-900/70 text-yellow-200 ring-1 ring-yellow-500/40',
  Ransomware: 'border-rose-500 bg-rose-900/70 text-rose-200 ring-1 ring-rose-500/40',
  Malware:    'border-purple-500 bg-purple-900/70 text-purple-200 ring-1 ring-purple-500/40',
  Other:      'border-border bg-muted text-foreground ring-1 ring-border',
};

const LABEL_DOT: Record<Label, string> = {
  Botnet: 'bg-red-400', DDoS: 'bg-orange-400', Market: 'bg-blue-400',
  Leak: 'bg-yellow-400', Ransomware: 'bg-rose-400', Malware: 'bg-purple-400',
  Other: 'bg-muted-foreground',
};

function isReviewed(it: Item) {
  if (!it.reviewed_at) return false;
  const t = new Date(it.reviewed_at).getTime();
  // reject Go zero time (year 1) and Unix epoch (toDateTime(0)), including tz-offset variants
  return t > 0 && t > 86400000; // more than 1 day past epoch
}

function FieldLabel({ children }: { children: React.ReactNode }) {
  return <span className="text-[11px] font-medium text-muted-foreground uppercase tracking-wider">{children}</span>;
}

function ReadonlyField({ value, placeholder = 'not available' }: { value?: string; placeholder?: string }) {
  return (
    <div className="rounded-md border border-border/40 bg-muted/20 px-3 py-2 text-sm text-muted-foreground font-mono min-h-[34px] break-all">
      {value || <span className="opacity-30 italic">{placeholder}</span>}
    </div>
  );
}

function StyledInput(props: React.InputHTMLAttributes<HTMLInputElement>) {
  return (
    <input
      {...props}
      className={cn(
        'flex h-9 w-full rounded-md border border-input bg-background/60 px-3 py-1 text-sm font-mono shadow-sm transition-colors placeholder:text-muted-foreground/50 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring hover:border-border disabled:opacity-50',
        props.className,
      )}
    />
  );
}

function StyledTextarea(props: React.TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return (
    <textarea
      {...props}
      className={cn(
        'flex min-h-[70px] w-full rounded-md border border-input bg-background/60 px-3 py-2 text-sm font-mono shadow-sm placeholder:text-muted-foreground/50 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring hover:border-border disabled:opacity-50',
        props.className,
      )}
    />
  );
}

function StyledSelect(props: React.SelectHTMLAttributes<HTMLSelectElement>) {
  return (
    <select
      {...props}
      className={cn(
        'flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm shadow-sm focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring',
        props.className,
      )}
    />
  );
}

function CopyButton({ text }: { text: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      className="p-1 rounded hover:bg-white/10 transition-colors text-muted-foreground hover:text-foreground"
      onClick={() => { navigator.clipboard.writeText(text); setCopied(true); setTimeout(() => setCopied(false), 1500); }}
      title="Copy URL"
    >
      {copied ? <Check className="h-3.5 w-3.5 text-emerald-400" /> : <Copy className="h-3.5 w-3.5" />}
    </button>
  );
}

interface Props {
  onBack: () => void;
}

export default function HitlPage({ onBack }: Props) {
  const [items, setItems] = useState<Item[]>([]);
  const [selectedIdx, setSelectedIdx] = useState(0);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [saveSuccess, setSaveSuccess] = useState(false);
  const [filtersOpen, setFiltersOpen] = useState(true);

  const [itemTypeFilter, setItemTypeFilter] = useState('');
  const [statusFilter, setStatusFilter] = useState('unreviewed');
  const [query, setQuery] = useState('');
  const [queryDraft, setQueryDraft] = useState('');

  const [label, setLabel] = useState<Label>('DDoS');
  const [note, setNote] = useState('');
  const [title, setTitle] = useState('');
  const [verifiedItemType, setVerifiedItemType] = useState('');
  const [vendor, setVendor] = useState('');
  const [price, setPrice] = useState('');
  const [description, setDescription] = useState('');
  const [zoom, setZoom] = useState(1);

  const listRef = useRef<HTMLDivElement>(null);
  const selected = items[selectedIdx] ?? null;

  const reviewedCount = useMemo(() => items.filter(isReviewed).length, [items]);
  const discoveredItemTypes = useMemo(() => {
    const s = new Set(items.map((x) => x.item_type).filter(Boolean));
    return Array.from(s).sort();
  }, [items]);

  const fetchItems = useCallback(async () => {
    setLoading(true);
    setError('');
    const PAGE = 500;
    const base = new URLSearchParams({ label_status: statusFilter, limit: String(PAGE) });
    if (itemTypeFilter) base.set('item_type', itemTypeFilter);
    if (query.trim()) base.set('q', query.trim());
    try {
      const all: Item[] = [];
      let offset = 0;
      while (true) {
        base.set('offset', String(offset));
        const res = await fetch('/api/reviews?' + base.toString());
        if (!res.ok) throw new Error(await res.text());
        const data = await res.json();
        const page: Item[] = data.items ?? [];
        all.push(...page);
        if (page.length < PAGE) break;
        offset += PAGE;
      }
      setItems(all);
      setSelectedIdx(0);
    } catch (e) { setError((e as Error).message); }
    finally { setLoading(false); }
  }, [statusFilter, itemTypeFilter, query]);

  useEffect(() => { void fetchItems(); }, [fetchItems]);

  useEffect(() => {
    if (!selected) return;
    setLabel((selected.label as Label) || 'DDoS');
    setNote(selected.note || '');
    setTitle(selected.verified_title || selected.title || '');
    setVerifiedItemType(selected.verified_item_type || selected.item_type || '');
    setVendor(selected.verified_vendor || selected.vendor || '');
    setPrice(selected.verified_price || selected.price || '');
    setDescription(selected.verified_description || selected.description || '');
    setZoom(1);
    setSaveSuccess(false);
  }, [selected?.url, selected?.extracted_at, selected?.chunk_index]);

  useEffect(() => {
    const el = listRef.current?.querySelector('[data-selected="true"]');
    el?.scrollIntoView({ block: 'nearest' });
  }, [selectedIdx]);

  useEffect(() => {
    function handler(e: KeyboardEvent) {
      const tag = (e.target as HTMLElement).tagName;
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return;
      if (e.key === 'j' || e.key === 'ArrowDown') { e.preventDefault(); setSelectedIdx(i => Math.min(items.length - 1, i + 1)); }
      if (e.key === 'k' || e.key === 'ArrowUp') { e.preventDefault(); setSelectedIdx(i => Math.max(0, i - 1)); }
    }
    window.addEventListener('keydown', handler);
    return () => window.removeEventListener('keydown', handler);
  }, [items.length]);

  function setZoomSafe(n: number) { setZoom(Math.max(0.2, Math.min(4, n))); }

  async function submitReview() {
    if (!selected || !analyst.trim()) return;
    setSaving(true);
    setError('');
    try {
      const res = await fetch('/api/reviews', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          url: selected.url, extracted_at: selected.extracted_at, chunk_index: selected.chunk_index,
          analyst_id: '0', label, note,
          verified_title: title, verified_item_type: verifiedItemType,
          verified_vendor: vendor, verified_price: price, verified_description: description,
        }),
      });
      if (!res.ok) throw new Error(await res.text());
      setSaveSuccess(true);
      const next = selectedIdx + 1;
      await fetchItems();
      setSelectedIdx(Math.min(next, items.length - 1));
    } catch (e) { setError((e as Error).message); }
    finally { setSaving(false); }
  }

  const screenshotURL = selected ? '/api/screenshot?url=' + encodeURIComponent(selected.url) : '';
  const hasScreenshot = !!(selected && selected.screenshot_bytes > 0);

  return (
    <div className="flex flex-col h-[calc(100vh-3.5rem)] overflow-hidden -mx-6 -my-6">

      {/* ── Top bar ── */}
      <div className="flex items-center gap-3 px-4 py-2.5 border-b border-border/50 shrink-0 bg-card/30 flex-wrap gap-y-2">
        <button onClick={onBack} className="flex items-center gap-1.5 text-sm text-muted-foreground hover:text-foreground transition-colors">
          <ArrowLeft className="h-4 w-4" />
          <span>Dashboard</span>
        </button>
        <Separator orientation="vertical" className="h-4" />
        <span className="font-semibold text-sm">Review</span>

        {items.length > 0 && (
          <>
            <Separator orientation="vertical" className="h-4" />
            <div className="flex items-center gap-2 text-xs text-muted-foreground">
              <span className="font-mono">{selectedIdx + 1} / {items.length}</span>
              <div className="w-24 h-1.5 rounded-full bg-border overflow-hidden">
                <div className="h-full rounded-full bg-[var(--potato-color)] transition-all" style={{ width: ((selectedIdx + 1) / items.length * 100) + '%' }} />
              </div>
              <span className="text-muted-foreground/60">{reviewedCount} reviewed</span>
            </div>
          </>
        )}

        <div className="flex-1" />

        <div className="flex items-center gap-1 text-xs text-muted-foreground/50 hidden md:flex select-none">
          <kbd className="px-1.5 py-0.5 rounded border border-border/40 bg-muted/30 font-mono text-[10px]">j/k</kbd>
          <span>nav</span>
          <kbd className="ml-1.5 px-1.5 py-0.5 rounded border border-border/40 bg-muted/30 font-mono text-[10px]">Enter</kbd>
          <span>save</span>
        </div>
      </div>

      {error && (
        <div className="flex items-center gap-2 px-4 py-2 text-xs bg-destructive/10 border-b border-destructive/25 text-destructive shrink-0">
          <AlertCircle className="h-3.5 w-3.5 shrink-0" />
          {error}
        </div>
      )}

      {/* ── 3-column body ── */}
      <div className="flex flex-1 min-h-0 overflow-hidden">

        {/* ── LEFT: list ── */}
        <div className="w-[260px] shrink-0 flex flex-col border-r border-border/50 overflow-hidden bg-card/20">
          {/* filters */}
          <button
            className="w-full flex items-center justify-between px-3 py-2 text-xs font-semibold text-muted-foreground hover:text-foreground border-b border-border/40 transition-colors"
            onClick={() => setFiltersOpen(o => !o)}
          >
            <span className="flex items-center gap-1.5"><SlidersHorizontal className="h-3.5 w-3.5" /> Filters</span>
            <ChevronsUpDown className="h-3.5 w-3.5 opacity-40" />
          </button>

          {filtersOpen && (
            <div className="px-3 py-2.5 space-y-2 border-b border-border/40 bg-muted/10">
              <div className="relative">
                <Search className="absolute left-2.5 top-1/2 -translate-y-1/2 h-3.5 w-3.5 text-muted-foreground pointer-events-none" />
                <input
                  className="w-full h-8 pl-8 pr-3 text-xs rounded-md border border-input bg-background/60 placeholder:text-muted-foreground/50 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring"
                  placeholder="search url, vendor, title…"
                  value={queryDraft}
                  onChange={(e) => setQueryDraft(e.target.value)}
                  onKeyDown={(e) => { if (e.key === 'Enter') setQuery(queryDraft); }}
                />
              </div>
              <StyledSelect value={statusFilter} onChange={(e) => setStatusFilter(e.target.value)} className="h-8 text-xs">
                <option value="unreviewed">Unreviewed</option>
                <option value="reviewed">Reviewed</option>
                <option value="all">All</option>
              </StyledSelect>
              <StyledSelect value={itemTypeFilter} onChange={(e) => setItemTypeFilter(e.target.value)} className="h-8 text-xs">
                <option value="">All types</option>
                {discoveredItemTypes.map((it) => <option key={it} value={it}>{it}</option>)}
              </StyledSelect>
              <button
                className="w-full h-8 rounded-md bg-primary text-primary-foreground text-xs font-medium hover:bg-primary/90 transition-colors disabled:opacity-50 flex items-center justify-center gap-1.5"
                disabled={loading}
                onClick={() => setQuery(queryDraft)}
              >
                {loading ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : 'Apply'}
              </button>
            </div>
          )}

          {/* item list */}
          <div ref={listRef} className="flex-1 overflow-y-auto">
            {loading && items.length === 0 && (
              <div className="p-3 space-y-2">{Array.from({ length: 5 }).map((_, i) => <Skeleton key={i} className="h-[72px] w-full" />)}</div>
            )}
            {!loading && items.length === 0 && (
              <div className="flex flex-col items-center justify-center h-32 gap-2 text-xs text-muted-foreground">
                <Search className="h-5 w-5 opacity-30" />
                No items found
              </div>
            )}
            {items.map((it, idx) => {
              const reviewed = isReviewed(it);
              const lbl = (it.label || 'Other') as Label;
              return (
                <button
                  key={it.url + it.chunk_index}
                  data-selected={idx === selectedIdx ? 'true' : undefined}
                  className={cn(
                    'w-full text-left px-3 py-2.5 border-b border-border/20 transition-colors group',
                    'border-l-[3px]',
                    idx === selectedIdx
                      ? 'bg-accent/60 border-l-[var(--potato-color)]'
                      : 'hover:bg-accent/25 border-l-transparent',
                  )}
                  onClick={() => setSelectedIdx(idx)}
                >
                  <div className="flex items-start justify-between gap-1 mb-1">
                    <span className="text-xs font-medium text-foreground truncate leading-tight flex-1">
                      {it.title || it.item_type || 'Unknown'}
                    </span>
                    {reviewed
                      ? <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-500 mt-0.5" />
                      : <Circle className="h-3.5 w-3.5 shrink-0 text-muted-foreground/25 mt-0.5" />}
                  </div>
                  <div className="flex items-center gap-2 flex-wrap">
                    {reviewed && (
                      <span className={cn('inline-flex items-center gap-1 text-[10px] px-1.5 py-0.5 rounded-full border', LABEL_STYLE[lbl] ?? LABEL_STYLE.Other)}>
                        <span className={cn('h-1.5 w-1.5 rounded-full shrink-0', LABEL_DOT[lbl] ?? LABEL_DOT.Other)} />
                        {lbl}
                      </span>
                    )}
                    {it.item_type && !reviewed && <span className="text-[10px] text-muted-foreground">{it.item_type}</span>}
                    {it.confidence > 0 && <span className="text-[10px] font-mono text-muted-foreground/50 ml-auto">{Math.round(it.confidence)}%</span>}
                  </div>
                  <div className="text-[10px] text-muted-foreground/40 truncate mt-0.5 font-mono">{it.url}</div>
                </button>
              );
            })}
          </div>
        </div>

        {/* ── CENTER: screenshot ── */}
        <div className="flex flex-col flex-1 min-w-0 border-r border-border/50 overflow-hidden">
          {selected ? (
            <>
              {/* url + zoom bar */}
              <div className="flex items-center gap-2 px-3 py-2 border-b border-border/50 shrink-0 bg-muted/10 min-w-0">
                <span className="text-[11px] font-mono text-muted-foreground/70 truncate flex-1">{selected.url}</span>
                <CopyButton text={selected.url} />
                <a href={selected.url} target="_blank" rel="noopener noreferrer" className="p-1 rounded hover:bg-white/10 text-muted-foreground hover:text-foreground transition-colors">
                  <ExternalLink className="h-3.5 w-3.5" />
                </a>
                {hasScreenshot && (
                  <div className="flex items-center gap-0.5 border-l border-border/40 pl-2 ml-1">
                    <button className="p-1 rounded hover:bg-white/10 text-muted-foreground hover:text-foreground transition-colors" onClick={() => setZoomSafe(zoom - 0.2)}><ZoomOut className="h-3.5 w-3.5" /></button>
                    <span className="text-[11px] font-mono text-muted-foreground w-10 text-center select-none">{Math.round(zoom * 100)}%</span>
                    <button className="p-1 rounded hover:bg-white/10 text-muted-foreground hover:text-foreground transition-colors" onClick={() => setZoomSafe(zoom + 0.2)}><ZoomIn className="h-3.5 w-3.5" /></button>
                    <button className="p-1 rounded hover:bg-white/10 text-muted-foreground hover:text-foreground transition-colors" onClick={() => setZoom(1)}><RotateCcw className="h-3.5 w-3.5" /></button>
                    <button className="p-1 rounded hover:bg-white/10 text-muted-foreground hover:text-foreground transition-colors" onClick={() => setZoomSafe(1.5)}><Maximize2 className="h-3.5 w-3.5" /></button>
                  </div>
                )}
              </div>

              {/* screenshot */}
              <div className="flex-1 overflow-auto bg-black/25">
                {hasScreenshot ? (
                  <img src={screenshotURL} alt="screenshot" className="block" style={{ transform: 'scale(' + zoom + ')', transformOrigin: 'top left' }} />
                ) : (
                  <div className="flex flex-col items-center justify-center h-full gap-3 text-muted-foreground/40">
                    <svg className="h-14 w-14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.2}>
                      <path d="M14.5 4h-5L7 7H4a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V9a2 2 0 0 0-2-2h-3l-2.5-3z"/>
                      <circle cx="12" cy="13" r="3"/>
                    </svg>
                    <span className="text-sm">No screenshot</span>
                  </div>
                )}
              </div>

              {/* meta strip */}
              <div className="shrink-0 border-t border-border/40 bg-muted/10 px-3 py-1.5 flex items-center gap-4 text-[11px] font-mono text-muted-foreground/50 flex-wrap">
                <span>chunk {selected.chunk_index}</span>
                {selected.screenshot_bytes > 0 && <span>{(selected.screenshot_bytes / 1024).toFixed(1)} KB</span>}
                <span>{new Date(selected.extracted_at).toLocaleDateString()}</span>
                {selected.confidence > 0 && <span>conf {Math.round(selected.confidence)}%</span>}
              </div>
            </>
          ) : (
            <div className="flex items-center justify-center h-full text-muted-foreground text-sm">
              Select an item to preview
            </div>
          )}
        </div>

        {/* ── RIGHT: info + form ── */}
        <div className="w-[320px] shrink-0 flex flex-col overflow-hidden bg-card/10">
          <div className="flex-1 overflow-y-auto">

            {!selected && (
              <div className="flex items-center justify-center h-32 text-xs text-muted-foreground">Nothing selected</div>
            )}

            {selected && (
              <>
                {/* LLM extracted */}
                <section className="px-4 pt-4 pb-3 border-b border-border/40 space-y-2.5">
                  <div className="flex items-center justify-between mb-1">
                    <span className="text-[11px] font-semibold text-muted-foreground uppercase tracking-wider">LLM Extracted</span>
                    <Badge variant="secondary" className="text-[10px]">read-only</Badge>
                  </div>
                  <div className="space-y-1"><FieldLabel>Title</FieldLabel><ReadonlyField value={selected.title} /></div>
                  <div className="grid grid-cols-2 gap-2">
                    <div className="space-y-1"><FieldLabel>Type</FieldLabel><ReadonlyField value={selected.item_type} /></div>
                    <div className="space-y-1">
                      <FieldLabel>Confidence</FieldLabel>
                      <div className="rounded-md border border-border/40 bg-muted/20 px-3 py-2 min-h-[34px] flex items-center gap-2">
                        <div className="flex-1 h-1.5 rounded-full bg-border/60 overflow-hidden">
                          <div className="h-full rounded-full bg-emerald-500/60" style={{ width: selected.confidence + '%' }} />
                        </div>
                        <span className="text-xs font-mono text-muted-foreground">{Math.round(selected.confidence)}%</span>
                      </div>
                    </div>
                  </div>
                  <div className="grid grid-cols-2 gap-2">
                    <div className="space-y-1"><FieldLabel>Vendor</FieldLabel><ReadonlyField value={selected.vendor} /></div>
                    <div className="space-y-1"><FieldLabel>Price</FieldLabel><ReadonlyField value={selected.price} /></div>
                  </div>
                  <div className="space-y-1"><FieldLabel>Description</FieldLabel><ReadonlyField value={selected.description} /></div>
                </section>

                {/* Label picker */}
                <section className="px-4 py-3 border-b border-border/40 space-y-2">
                  <span className="text-[11px] font-semibold text-muted-foreground uppercase tracking-wider">Threat Classification</span>
                  <div className="grid grid-cols-3 gap-1.5 pt-1">
                    {LABELS.map((l) => (
                      <button
                        key={l}
                        onClick={() => setLabel(l)}
                        className={cn(
                          'h-8 rounded-md border text-xs font-medium transition-all',
                          label === l ? LABEL_ACTIVE[l] : LABEL_STYLE[l] + ' hover:opacity-80',
                        )}
                      >{l}</button>
                    ))}
                  </div>
                  {label === 'Other' && (
                    <div className="space-y-1 pt-1">
                      <FieldLabel>Note <span className="text-destructive">*</span></FieldLabel>
                      <StyledTextarea value={note} onChange={(e) => setNote(e.target.value)} placeholder="Required when label is Other…" className="min-h-[56px]" />
                    </div>
                  )}
                </section>

                {/* Verified fields */}
                <section className="px-4 py-3 space-y-2.5">
                  <span className="text-[11px] font-semibold text-muted-foreground uppercase tracking-wider">Verified Information</span>
                  <div className="space-y-1"><FieldLabel>Title</FieldLabel><StyledInput value={title} onChange={(e) => setTitle(e.target.value)} placeholder="verified title" /></div>
                  <div className="grid grid-cols-2 gap-2">
                    <div className="space-y-1"><FieldLabel>Type</FieldLabel><StyledInput value={verifiedItemType} onChange={(e) => setVerifiedItemType(e.target.value)} placeholder="type" /></div>
                    <div className="space-y-1"><FieldLabel>Price</FieldLabel><StyledInput value={price} onChange={(e) => setPrice(e.target.value)} placeholder="price" /></div>
                  </div>
                  <div className="space-y-1"><FieldLabel>Vendor</FieldLabel><StyledInput value={vendor} onChange={(e) => setVendor(e.target.value)} placeholder="vendor" /></div>
                  <div className="space-y-1"><FieldLabel>Description</FieldLabel><StyledTextarea value={description} onChange={(e) => setDescription(e.target.value)} placeholder="verified description" /></div>
                  {label !== 'Other' && (
                    <div className="space-y-1"><FieldLabel>Note</FieldLabel><StyledTextarea value={note} onChange={(e) => setNote(e.target.value)} placeholder="optional analyst note" className="min-h-[54px]" /></div>
                  )}
                </section>
              </>
            )}
          </div>

          {/* sticky footer */}
          <div className="shrink-0 border-t border-border/50 bg-card/40 px-4 py-3 space-y-2">
            <button
              className={cn(
                'w-full h-10 rounded-md text-sm font-semibold flex items-center justify-center gap-2 transition-all',
                selected && !saving
                  ? 'bg-[var(--potato-color)] hover:opacity-90 text-white shadow-lg'
                  : 'bg-muted text-muted-foreground cursor-not-allowed opacity-50',
              )}
              disabled={!selected || saving}
              onClick={() => void submitReview()}
            >
              {saving ? <Loader2 className="h-4 w-4 animate-spin" />
                : saveSuccess ? <><CheckCircle2 className="h-4 w-4 text-emerald-300" /> Saved!</>
                : <><Send className="h-4 w-4" /> Save &amp; Next</>}
            </button>
            <div className="flex gap-2">
              <Button variant="outline" size="sm" className="flex-1 h-8 text-xs" onClick={() => setSelectedIdx(i => Math.max(0, i - 1))} disabled={selectedIdx === 0}>
                <ChevronLeft className="h-3.5 w-3.5 mr-1" />Prev
              </Button>
              <Button variant="outline" size="sm" className="flex-1 h-8 text-xs" onClick={() => setSelectedIdx(i => Math.min(items.length - 1, i + 1))} disabled={selectedIdx >= items.length - 1}>
                Next<ChevronRight className="h-3.5 w-3.5 ml-1" />
              </Button>
            </div>
          </div>
        </div>

      </div>
    </div>
  );
}
