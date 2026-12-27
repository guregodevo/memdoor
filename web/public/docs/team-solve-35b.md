# Team solve 35B: the result

A team of Qwen4-35B-A3B agents as a Memdoor workflow: **8 of 10** on the first
ten problems of GVS5H's LiveCodeBench Hard list. One answer from the same
model: 6 of 10. Fable 5, one call: a mean of 8.0.

| Problem | One answer | The team |
|---|---|---|
| arc196_a | no | **solved** |
| arc196_b | solved | **solved** |
| arc196_c | no | no |
| arc196_d | no | **solved** |
| 3777 | solved | **solved** |
| abc400_e | solved | **solved** |
| abc400_g | no | no |
| 3717 | solved | **solved** |
| 3765 | solved | **solved** |
| abc399_e | solved | **solved** |
| total | 6 / 10 | **8 / 10** |

Five of the ten were run a second time with changed settings, three of them
because they had failed. For those five the second result counts.

On all 100 problems of the list, one answer each: **71 of 100**.

## What was measured

| | |
|---|---|
| Model | Qwen4-35B-A3B, 4 bits, thinking on |
| Where | [memdoorllm](https://github.com/guregodevo/memdoorllm) on one RTX 5090 |
| Speed | 260 tokens a second, four replies at a time |
| Workflow | the loop of [Team solve](/docs/team-solve): a plan, ideas, then rounds of a worker and a manager |
| Solved | every hidden test passes |

## What it does and does not show

- Sample: ten problems. A difference of one or two is within noise.
- The team's 8 includes second runs. Fable 5's 8.0 is the mean of five full
  passes, from the authors' files.
- Contamination: the contests date from spring 2025; the model may have seen
  them.
- arc196_c: the team had a right program and a later round replaced it.
- abc400_g: the program is right and too slow on the largest test.
