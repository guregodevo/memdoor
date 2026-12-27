import { useEffect, useRef, useState } from 'react';
import 'asciinema-player/dist/bundle/asciinema-player.css';

// WorkflowDemo plays REAL `memdoor tui` sessions, the workflow one recorded 2026-12-27 on a
// clean checkout of this repository: one sentence typed, the coder loading
// the workflow skill, writing the task files, calling its workflow tool, and
// the DAG drawing itself in the window until `■ … done`. Each cast is the
// screen sampled four times a second (colours kept); nothing is added,
// reordered or sped up beyond the player's idle cut. The three takes show
// the range a busy developer asks for: a chain, a release with an approval
// gate, a five-way fan-out that reads five articles at once.
//
// To re-record: a clean checkout, a 96x30 tmux pane running `memdoor tui`,
// the sentence typed a key at a time, the pane sampled with capture-pane -e
// into an asciinema v2 file until the run's ■ line.
// The gate take plays first (2026-10-10 audit): a first visit to a coding
// agent's page saw a CIFAR-10 training recipe and filed it under ML ops. The
// poster is the frame before the cast loads, and the still for anyone who
// prefers reduced motion.
// Tabs, the things it is (the maintainer, 2026-10-11: "Workflows / Headless /
// Cost saving"; 2026-10-26: "the story of local model with peer features";
// 2026-11-06: the No babysitting tab removed; 2026-12-27: the Team mode tab and
// the review loop removed). Each is a real session.
const TAKES = [
  {
    key: 'workflows',
    // The one demo of a workflow made from a sentence (the maintainer,
    // 2026-12-27); the caption is the sentence as it was typed.
    label: 'Create a workflow',
    ask: 'I want a release-check workflow: run go vet and the tests in parallel, then write RELEASE_NOTES.md from the last 8 commits, then wait for my approval, then announce the first bullet of the notes. Run it.',
    cast: '/workflow-release-2026-12-27.cast',
    poster: 'npt:0:35.3',
    what: 'one sentence → Memdoor writes the files → runs them → waits for your approval → done',
  },
  {
    // Recorded 2026-10-24 against Google Cloud Shell: one line from a laptop,
    // the ssh door, no --dir. The turn runs on the box, in its home, and the
    // answer and the receipt come back; the conversation stays there.
    key: 'ssh',
    label: 'A box over ssh',
    ask: 'memdoor --gateway ssh://box run "write hello.py that prints this machine\'s hostname, run it"',
    cast: '/ssh-door.cast',
    poster: 'npt:0:4.4',
    what: 'the run on the box, in its home · the answer and the receipt here · memdoor resume reopens it',
  },
  {
    // Recorded 2026-10-26: the window on a laptop with no GPU, the box a
    // g2-standard-16 with one L4 serving Qwen3.8-27B through memdoorllm, Memdoor on
    // it through the ssh door, named as a peer. The turn runs there, on its
    // model; the edit, the run and the answer come back here.
    key: 'local',
    label: 'Your own model',
    ask: '@box:coder add a -k flag to main.go that prints the Kelvin value as well, then run it',
    cast: '/local-model.cast',
    poster: 'npt:2:17',
    what: 'the box runs Qwen3.8-27B on its own GPU · the laptop has no GPU and no key for it · the patch, the run and the answer land here',
  },
  {
    key: 'cost',
    label: 'Cost saving',
    ask: 'Where does a turn give up when the same tool keeps failing?',
    // Recorded 2026-12-27, v1.852.0 on glm-5.3-flash, Jev judging.
    cast: '/judged-reads-2026-12-27.cast',
    poster: 'npt:0:8.6',
    what: 'jgrep kept 10 of 15 hunks · the answer with its files and lines',
  },
] as const;

export function WorkflowDemo() {
  const [take, setTake] = useState<(typeof TAKES)[number]>(TAKES[0]);
  const host = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const el = host.current;
    if (!el) return;
    const still = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    let player: { dispose(): void } | undefined;
    let cancelled = false;
    import('asciinema-player').then((ap) => {
      if (cancelled) return;
      player = ap.create(take.cast, el, {
        autoPlay: !still,
        loop: !still,
        preload: true,
        idleTimeLimit: 1.2,
        speed: 1.5,
        fit: 'width',
        controls: 'auto',
        theme: 'asciinema',
        poster: take.poster,
      });
    });
    return () => {
      cancelled = true;
      player?.dispose();
    };
  }, [take]);

  return (
    <div className="mx-auto w-full max-w-4xl text-left">
      <div className="mb-3 flex flex-wrap gap-2">
        {TAKES.map((t) => (
          <button
            key={t.key}
            type="button"
            onClick={() => setTake(t)}
            className={
              'rounded-full border px-3 py-1 text-xs transition ' +
              (t.key === take.key
                ? 'border-white bg-white text-neutral-900'
                : 'border-neutral-700 text-neutral-300 hover:border-neutral-400')
            }
          >
            {t.label}
          </button>
        ))}
      </div>
      <p className="mb-3 text-sm text-neutral-300">
        <span className="text-neutral-400">You say: </span>
        <span className="italic">“{take.ask}”</span>
      </p>
      <div ref={host} className="overflow-hidden rounded-xl border border-neutral-700 shadow-lg" />
      {take.what && <p className="mt-2 text-center text-xs text-neutral-400">{take.what}</p>}
    </div>
  );
}
