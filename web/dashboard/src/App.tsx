import { useState } from 'react';
import { PotatoIcon } from './components/PotatoIcon';
import DashboardPage from './pages/DashboardPage';
import HitlPage from './pages/HitlPage';

type View = 'dashboard' | 'hitl';

export function App() {
  const [view, setView] = useState<View>('dashboard');

  return (
    <div className="min-h-screen bg-background text-foreground flex flex-col">
      {/* Top nav */}
      <header className="border-b border-border/60 bg-card/40 backdrop-blur-sm sticky top-0 z-50">
        <div className="max-w-[1600px] mx-auto px-6 h-14 flex items-center gap-3">
          <PotatoIcon className="h-6 w-6" />
          <span className="font-bold text-base text-potato-color tracking-tight">potato</span>
          <div className="flex-1" />
          <nav className="flex items-center gap-1">
            <button
              onClick={() => setView('dashboard')}
              className={`px-3 py-1.5 rounded-md text-sm font-medium transition-colors ${
                view === 'dashboard'
                  ? 'bg-accent text-accent-foreground'
                  : 'text-muted-foreground hover:text-foreground hover:bg-accent/50'
              }`}
            >
              Overview
            </button>
            <button
              onClick={() => setView('hitl')}
              className={`px-3 py-1.5 rounded-md text-sm font-medium transition-colors ${
                view === 'hitl'
                  ? 'bg-accent text-accent-foreground'
                  : 'text-muted-foreground hover:text-foreground hover:bg-accent/50'
              }`}
            >
              Review
            </button>
          </nav>
        </div>
      </header>

      {/* Page content */}
      <main className="flex-1 max-w-[1600px] mx-auto w-full px-6 py-6">
        {view === 'dashboard' && (
          <DashboardPage onNavigateToHitl={() => setView('hitl')} />
        )}
        {view === 'hitl' && (
          <HitlPage onBack={() => setView('dashboard')} />
        )}
      </main>
    </div>
  );
}
