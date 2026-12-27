import { useEffect, useRef } from 'react';
import 'asciinema-player/dist/bundle/asciinema-player.css';

// DemoGallery: every demo on the page as its own take, each a REAL recorded
// `memdoor tui` session (nothing scripted, nothing reordered). A card shows
// a still of its take and plays on click; nothing autoplays here, the hero
// already does. The maintainer, 2026-10-02: "put more demos videos for each demos like
// a gallery".
const DEMOS = [
  {
    title: 'The review loop',
    ask: '/workflow run issue-to-pr 3: reproduce GitHub issue #3, fix it, write the PR, wait for my review.',
    cast: '/review-loop.cast',
    poster: 'npt:0:31',
    note: 'failing test → fix → gate → "name both lines" → fixed → approved → PR · real repo, 3 min',
  },
  {
    title: 'A chain',
    ask: 'List the last 10 commits, summarize them in three bullets, have an agent write DIGEST.md.',
    cast: '/workflow-digest-2026-12-27.cast',
    poster: 'npt:0:17.5',
    note: 'command → llm → agent · 30 s',
  },
  {
    title: 'A gate',
    ask: 'Vet and tests in parallel, release notes, wait for my approval, announce.',
    cast: '/workflow-release-2026-12-27.cast',
    poster: 'npt:0:35.3',
    note: 'two at once → merge → waits for you → goes on',
  },
  {
    title: 'A team on a ledger',
    ask: '/workflow run team-solve — a planner, two ideators, a solver and a manager, fresh contexts talking through files on disk (the GVS5H method).',
    cast: '/team-solve-2026-12-27.cast',
    poster: 'npt:1:30',
    note: 'plan → two at once → solve → samples → review → repair → the final check decides · 8 steps',
  },
  {
    title: 'Your own model, on your own box',
    ask: '@box:coder add a -k flag to main.go that prints the Kelvin value as well, then run it — asked from a laptop with no GPU, answered by Qwen3.8-27B through memdoorllm on the box\'s L4.',
    cast: '/local-model.cast',
    poster: 'npt:2:17',
    note: 'a peer named once · the turn runs on the box, on its model · the patch, the run and the answer come back',
  },
  {
    title: 'A fan-out',
    ask: 'Deep research on the top 5 Hacker News stories: read each article, summarize each.',
    cast: '/workflow-hn-2026-12-27.cast',
    poster: 'npt:0:19.5',
    note: 'one fetch → five readers at once → one merge',
  },
  {
    title: 'The graph',
    ask: '/workflow:digest, then /workflow and Enter on the run.',
    cast: '/demo-panel-2026-12-27.cast',
    poster: 'npt:0:12.2',
    note: 'the panel: runs, and a run\'s graph with every task\'s time',
  },
  {
    // Recorded 2026-12-27 on a two-file Python project, the released v1.852.0 on glm-5.3-flash. The frames are the
    // session's own; the last one is held so it can be read.
    title: 'A fix, its test, the receipt',
    ask: 'reject discounts above 100% with a ValueError, add a test, run the tests',
    cast: '/fix-and-test.cast',
    poster: 'npt:0:15',
    note: 'two files read → one diff → tests run → ✓ checked: 2 files changed · PASS · 15 s',
  },
  {
    // Recorded 2026-12-26 on a two-file Go project, the window on glm-5.3-flash, Jev judging.
    title: 'The suggested next message',
    ask: 'Why does TestTotal fail? Explain only, change nothing. Then Tab and Enter.',
    cast: '/suggest-next.cast',
    poster: 'npt:0:12',
    note: 'the turn ends → "Fix it." in grey → Tab, Enter → fixed, tests pass',
  },
  {
    title: 'Judged reads',
    ask: 'Where does a turn give up when the same tool keeps failing?',
    cast: '/judged-reads-2026-12-27.cast',
    poster: 'npt:0:8.6',
    note: 'jgrep kept 10 of 15 hunks · the answer with its files and lines',
  },
] as const;
// The cron, /model and MCP takes (demo-cron, demo-model, demo-mcp) left the
// landing on 2026-10-10: on a first visit they read as "many features" when
// the page says one idea. They stay in web/public for the docs.

function Card({ d }: { d: (typeof DEMOS)[number] }) {
  const host = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = host.current;
    if (!el) return;
    let player: { dispose(): void } | undefined;
    let cancelled = false;
    import('asciinema-player').then((ap) => {
      if (cancelled) return;
      player = ap.create(d.cast, el, {
        autoPlay: false,
        loop: false,
        preload: false,
        idleTimeLimit: 1.2,
        speed: 1.5,
        fit: 'width',
        controls: true,
        theme: 'asciinema',
        poster: d.poster,
      });
    });
    return () => {
      cancelled = true;
      player?.dispose();
    };
  }, [d]);
  return (
    <div className="flex flex-col rounded-2xl border border-neutral-800 bg-neutral-900 p-4">
      <div className="mb-1 text-sm font-semibold text-white">{d.title}</div>
      <p className="mb-3 text-xs text-neutral-400">
        <span className="text-neutral-400">You say: </span>
        <span className="italic">“{d.ask}”</span>
      </p>
      <div ref={host} className="overflow-hidden rounded-lg border border-neutral-700" />
      <div className="mt-2 text-center text-[11px] text-neutral-400">{d.note}</div>
    </div>
  );
}

export function DemoGallery() {
  return (
    <div className="grid grid-cols-1 gap-5 md:grid-cols-2">
      {DEMOS.map((d) => (
        <Card key={d.title} d={d} />
      ))}
    </div>
  );
}
