import { useEffect } from 'react';
import { CoderHeader } from './CoderLandingPage';
import { Cast } from './Cast';
import { setMeta } from '../meta';

// THE WORKFLOW CATALOG (the maintainer, 2026-10-04: "instead of Features let's write
// Workflows", "like a catalog of workflows"). Every entry is a workflow that
// exists as files and has run; the steps column is its real graph, read from
// its task files. A cast is a real session of that workflow, never a mock —
// and an entry WITHOUT a cast is not listed (the maintainer, 2026-10-05: "remove those
// that don't have demo").
type Entry = {
  name: string;
  kind: string;
  what: string;
  steps: string;
  gate?: string;
  run: string;
  cast?: { src: string; poster: string };
  source?: { label: string; href: string };
  results?: { label: string; href: string };
  result?: { label: string; href: string };
};

const CATALOG: Entry[] = [
  {
    name: 'team-solve',
    kind: 'From a paper',
    what: "GVS5H's multi-agent harness for hard programming problems: a planner, ideators, a manager and workers, each from a fresh context, talking only through files, with a script that runs the samples deciding success. The authors' own loop, rebuilt as a workflow with their exact prompts on Qwen3.8-27B, solved 49 of 50 runs on the first ten LiveCodeBench Hard problems over five passes (10, 10, 10, 10, 9): a mean of 9.8 against 9.6 for the authors' own harness and 8.0 for Fable 5 alone, every run published. On these ten the authors' own data put Fable at 80 and their harness at 96, the gap the workflow reproduces; across their full 100, 92.4 and 90.4.",
    steps: 'plan → ideate-a + ideate-b → solve → test → review → repair → verify',
    run: 'memdoor workflow run team-solve --wait',
    cast: { src: '/team-solve-2026-12-27.cast', poster: 'npt:1:30' },
    source: { label: 'GVS5H: five Qwen3.8-27B models match Fable 5 on LiveCodeBench Hard', href: 'https://github.com/slee-persis/GVS5H' },
    results: { label: 'All 50 runs: every request, reply, program, grade and cost', href: 'https://github.com/guregodevo/memdoor/tree/main/examples/workflows/team-solve/bench/results/parity-5pass' },
    result: { label: '9.8 of 10 against Fable 5\'s 8.0: the result, on one page', href: '/docs/team-solve' },
  },
  {
    name: 'karpathy-recipe',
    kind: 'From an article',
    what: 'Karpathy\'s recipe for training neural networks, on CIFAR-10: the data, a skeleton whose loss at init must be −log(10), baselines, an 8-image overfit, then plans for the GPU run. Built by article-to-workflow.',
    steps: 'fetch → data → skeleton → baselines → regularize → tune · plans → approve → squeeze',
    gate: 'You read the GPU and data plans and approve the spend.',
    run: 'memdoor workflow run karpathy-recipe',
    cast: { src: '/workflow-karpathy.cast', poster: 'npt:0:31' },
    source: { label: 'A Recipe for Training Neural Networks', href: 'https://karpathy.github.io/2019/04/25/recipe/' },
  },
  {
    name: 'issue-to-pr',
    kind: 'Code',
    what: 'Reads a GitHub issue, reproduces it with a failing test, fixes it, writes the PR, and opens it after your review. One comment at the gate sends the fix back.',
    steps: 'issue + branch → reproduce → fix → pr → review → open',
    gate: 'You review the fix and the diff before anything is pushed.',
    run: 'memdoor workflow run issue-to-pr --partition <issue number>',
    cast: { src: '/review-loop.cast', poster: 'npt:0:31' },
  },
  {
    name: 'release-check',
    kind: 'Code',
    what: 'Vet and tests in parallel, release notes from the recent commits, then waits for your approval before announcing.',
    steps: 'vet + tests → changelog → approve → announce',
    gate: 'Nothing is announced until you approve.',
    run: 'memdoor workflow run release-check',
    cast: { src: '/workflow-release-2026-12-27.cast', poster: 'npt:0:35.3' },
  },
  {
    name: 'digest',
    kind: 'Code',
    what: "The project's last ten commits, summarized in three bullets and written to DIGEST.md.",
    steps: 'log → summary → digest',
    run: 'memdoor workflow run digest',
    cast: { src: '/workflow-digest-2026-12-27.cast', poster: 'npt:0:17.5' },
  },
  {
    name: 'ship',
    kind: 'This repo',
    what: 'How Memdoor itself is released: build, vet, the Go suite, the unused-code check and the web type check in parallel, a red one blocking the rest; push; your yes; deploy; then memdoor.ai read back — the served version, the health routes, a screenshot of the home page. It never commits: it ships what is committed.',
    steps: 'clean → build + vet + tests + unused + web → push → approve → deploy → verify → page',
    gate: 'Nothing is deployed until you approve.',
    run: 'memdoor workflow run ship --partition $(git rev-parse --short HEAD)',
    cast: { src: '/workflow-ship.cast', poster: 'npt:0:14' },
  },
  {
    name: 'review',
    kind: 'This repo',
    what: 'The review loop on one commit: findings cited file:line and verified by running, the untouched files swept for the same class of claim, written to a review you read at the gate; then the fixes applied and committed, and vet plus the suite on the result. Its first run found a real defect in a commit shipped an hour before.',
    steps: 'review → approve → fix → check',
    gate: 'You read the review before anything is changed.',
    run: 'memdoor workflow run review --partition <commit>',
    cast: { src: '/workflow-review-2026-12-27.cast', poster: 'npt:1:00.2' },
  },
  {
    name: 'tui-check',
    kind: 'This repo',
    what: 'The real terminal, tested: a tmux pane runs memdoor tui against the gateway, types a prompt in a scratch project, keeps the screen, and the assertion is on the file the turn made — never on the echoed prompt, which is how its own first run passed falsely.',
    steps: 'tui → assert',
    run: 'memdoor workflow run tui-check',
    cast: { src: '/workflow-tui-check-2026-12-27.cast', poster: 'npt:0:7.2' },
  },
];

export function WorkflowCatalogPage() {
  useEffect(() => {
    setMeta({
      title: 'Workflows — a catalog of agent workflows that have run, each with its real session',
      description:
        'Every entry is a workflow that exists as task files and has run: team-solve, karpathy-recipe, issue-to-pr, release-check, digest, ship, review, tui-check. A graph of steps with a proof per step and a gate where a person decides, recorded live.',
      path: '/workflows',
    });
  }, []);
  return (
    <div className="flex min-h-screen flex-col bg-white text-neutral-800">
      <div className="bg-neutral-950 text-white">
        <CoderHeader dark />
        <section className="mx-auto w-full max-w-6xl px-6 pb-14 pt-10 sm:px-12">
          <div className="mb-3 text-xs uppercase tracking-[0.2em] text-neutral-400">Workflows</div>
          <h1 className="mb-4 text-4xl font-bold tracking-tight sm:text-5xl">Workflows: the deterministic harness</h1>
        </section>
      </div>
      <main className="mx-auto w-full max-w-6xl flex-1 px-6 py-14 sm:px-12">
        <div className="grid grid-cols-1 gap-8">
          {CATALOG.map((w) => (
            <article key={w.name} id={w.name} className="scroll-mt-4 rounded-2xl border border-neutral-200 p-6 sm:p-8">
              <div className="mb-2 flex flex-wrap items-baseline gap-3">
                <h2 className="font-mono text-xl font-semibold text-neutral-900">{w.name}</h2>
                <span className="rounded-full bg-neutral-100 px-2.5 py-0.5 text-xs text-neutral-500">{w.kind}</span>
              </div>
              <p className="mb-4 max-w-3xl text-sm leading-relaxed text-neutral-600">{w.what}</p>
              <dl className="mb-4 grid max-w-3xl grid-cols-[5rem_1fr] gap-x-4 gap-y-2 text-sm">
                <dt className="text-neutral-400">Steps</dt>
                <dd className="font-mono text-[13px] text-neutral-800">{w.steps}</dd>
                {w.gate && (
                  <>
                    <dt className="text-neutral-400">Gate</dt>
                    <dd className="text-neutral-700">{w.gate}</dd>
                  </>
                )}
                {w.source && (
                  <>
                    <dt className="text-neutral-400">Source</dt>
                    <dd>
                      <a href={w.source.href} className="text-neutral-700 underline underline-offset-4 hover:text-neutral-900">
                        {w.source.label}
                      </a>
                    </dd>
                  </>
                )}
                {w.result && (
                  <>
                    <dt className="text-neutral-400">Result</dt>
                    <dd>
                      <a href={w.result.href} className="text-neutral-700 underline underline-offset-4 hover:text-neutral-900">
                        {w.result.label}
                      </a>
                    </dd>
                  </>
                )}
                {w.results && (
                  <>
                    <dt className="text-neutral-400">Results</dt>
                    <dd>
                      <a href={w.results.href} className="text-neutral-700 underline underline-offset-4 hover:text-neutral-900">
                        {w.results.label}
                      </a>
                    </dd>
                  </>
                )}
                <dt className="text-neutral-400">Run</dt>
                <dd>
                  <code className="rounded bg-neutral-100 px-2 py-1 text-[13px] text-neutral-800">{w.run}</code>
                </dd>
              </dl>
              {w.cast && (
                <div className="mt-6 max-w-3xl">
                  <Cast src={w.cast.src} poster={w.cast.poster} />
                </div>
              )}
            </article>
          ))}
        </div>
        <p className="mt-12 text-center text-sm text-neutral-500">
          How they work, and how to write your own:{' '}
          <a href="/docs/workflows" className="text-neutral-800 underline underline-offset-4">the workflows guide</a>.
        </p>
      </main>
    </div>
  );
}
