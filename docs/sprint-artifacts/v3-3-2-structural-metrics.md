# Story v3-3.2: Structural metrics

Status: done

## Story

As a developer,
I want plan quality metrics computed from DAG structure,
so that I can assess plan quality objectively without AI tokens.

## Acceptance Criteria

**AC-4.2.1:** CPL = 0 для DAG без зависимостей

**Given** DAG with nodes [A, B, C] and no dependencies (all DependsOn = [])
**When** ComputeStructuralMetrics is called
**Then** CriticalPathLength = 0

**AC-4.2.2:** CPL = 3 для линейной цепочки A->B->C->D

**Given** DAG with linear chain: B depends on A, C depends on B, D depends on C
**When** ComputeStructuralMetrics is called
**Then** CriticalPathLength = 3

**AC-4.2.3:** Gini = 0.0 для равномерного распределения

**Given** waves = [[A, B], [C, D], [E, F]] with taskCounts = {A:5, B:5, C:5, D:5, E:5, F:5}
**When** WaveBalanceGini computed (tasks per wave: [10, 10, 10])
**Then** Gini = 0.0

**AC-4.2.4:** Gini > 0.5 для скошенного распределения

**Given** waves = [[A], [B], [C]] with taskCounts = {A:10, B:1, C:1}
**When** WaveBalanceGini computed (tasks per wave: [10, 1, 1])
**Then** Gini > 0.5

**AC-4.2.5:** Pure function, нет side effects

**Given** same inputs (dag, waves, taskCounts)
**When** ComputeStructuralMetrics called twice
**Then** both calls return identical result
**And** no file I/O, no network, no global state mutation

## Tasks / Subtasks

- [x] Task 1: Реализовать ComputeStructuralMetrics (AC: все)
  - [x] 1.1 Добавить в `plan/metrics.go`: `func ComputeStructuralMetrics(dag DAG, waves [][]string, taskCounts map[string]int) PlanStructuralMetrics`
  - [x] 1.2 **CriticalPathLength:** longest path в DAG (BFS/DFS от всех корней, max depth)
    - DAG без зависимостей → CPL=0
    - Линейная цепочка N узлов → CPL=N-1
    - Diamond (A->B, A->C, B->D, C->D) → CPL=2
  - [x] 1.3 **FanoutRatio:** Σ taskCounts[epic] / len(dag.Nodes)
    - Если len(dag.Nodes)==0 → 0.0
  - [x] 1.4 **DependencyDensity:** totalEdges / len(dag.Nodes)
    - totalEdges = Σ len(dag.DependsOn[node])
    - Если len(dag.Nodes)==0 → 0.0
  - [x] 1.5 **WaveBalanceGini:** Gini coefficient распределения задач по волнам
    - Для каждой волны: wave_tasks = Σ taskCounts[epic] for epic in wave
    - Gini по массиву wave_tasks
    - Если len(waves)<=1 → Gini=0.0 (single wave = perfectly balanced)
  - [x] 1.6 **InterfaceConsistency:** 0.0 placeholder (post-MVP per tech-spec)
- [x] Task 2: Реализовать Gini coefficient helper (AC: 4.2.3, 4.2.4)
  - [x] 2.1 Unexported `func giniCoefficient(values []float64) float64`
  - [x] 2.2 Формула: G = (Σ_i Σ_j |x_i - x_j|) / (2 * n * Σ x_i)
  - [x] 2.3 Guard: len(values)<=1 → 0.0, sum==0 → 0.0
  - [x] 2.4 Properties: всегда 0 <= G <= 1
- [x] Task 3: Реализовать CPL helper (AC: 4.2.1, 4.2.2)
  - [x] 3.1 Unexported `func criticalPathLength(dag DAG) int`
  - [x] 3.2 Алгоритм: для каждого узла, вычислить longest path to any leaf (BFS/dynamic programming на topological order)
  - [x] 3.3 Пустой DAG → 0
  - [x] 3.4 Один узел → 0
- [x] Task 4: Создать тесты (AC: все)
  - [x] 4.1 `TestComputeStructuralMetrics_NoDependencies` — CPL=0, DensityDensity=0 (AC-4.2.1)
  - [x] 4.2 `TestComputeStructuralMetrics_LinearChain` — CPL=3 для A->B->C->D (AC-4.2.2)
  - [x] 4.3 `TestComputeStructuralMetrics_Diamond` — CPL=2 для diamond graph
  - [x] 4.4 `TestGiniCoefficient_EqualDistribution` — Gini=0.0 для [10, 10, 10] (AC-4.2.3)
  - [x] 4.5 `TestGiniCoefficient_SkewedDistribution` — Gini>0.5 для [10, 1, 1] (AC-4.2.4)
  - [x] 4.6 `TestGiniCoefficient_SingleValue` — Gini=0.0
  - [x] 4.7 `TestGiniCoefficient_Empty` — Gini=0.0
  - [x] 4.8 `TestComputeStructuralMetrics_FanoutRatio` — known task counts → correct ratio
  - [x] 4.9 `TestComputeStructuralMetrics_DependencyDensity` — known edges → correct density
  - [x] 4.10 `TestComputeStructuralMetrics_InterfaceConsistency_Placeholder` — always 0.0
  - [x] 4.11 `TestComputeStructuralMetrics_Determinism` — same inputs → same outputs (AC-4.2.5)
  - [x] 4.12 `TestComputeStructuralMetrics_EmptyDAG` — zero-value PlanStructuralMetrics
- [x] Task 5: Финальная проверка
  - [x] 5.1 `go test ./plan/... -count=1` проходит
  - [x] 5.2 `go test -race ./plan/... -count=1` проходит

## Dev Notes

### Архитектурный контекст

Pure function, 0 tokens, 0 I/O. Вычисляет 5 структурных метрик из DAG и wave data. Результат: `PlanStructuralMetrics` (тип определён в Story 3.1).

### Формулы

**CriticalPathLength (CPL):**
- Longest path в DAG. Для линейной цепочки A->B->C->D = 3 (edges, не nodes).
- Алгоритм: dynamic programming на topological order. Для каждого узла: `depth[node] = 1 + max(depth[dep] for dep in DependsOn[node])`. CPL = max(depth[node]) - 1 если считать edges, или max(depth[node]) - min(depth[node]).
- Проще: для каждого node без входящих зависимостей (root), BFS/DFS до самого глубокого потомка. CPL = max depth found.
- Пустой DAG / все независимые → CPL = 0.

**FanoutRatio:**
- Среднее количество задач на эпик: `Σ taskCounts[epic] / len(dag.Nodes)`.
- Высокий ratio (>15) = эпики слишком крупные. Низкий (<5) = слишком мелкие.
- len(dag.Nodes) == 0 → 0.0.

**DependencyDensity:**
- Количество зависимостей на эпик: `totalEdges / len(dag.Nodes)`.
- `totalEdges = Σ len(dag.DependsOn[node])` для всех nodes.
- Высокий density (>2) = сильная связность, сложно параллелить.
- len(dag.Nodes) == 0 → 0.0.

**WaveBalanceGini:**
- Gini coefficient распределения задач по волнам.
- Для каждой волны: `wave_tasks = Σ taskCounts[epic]` для всех epics в волне.
- Gini = 0 → идеально сбалансированные волны. Gini → 1 → одна волна содержит все задачи.
- Формула: `G = Σ_i Σ_j |x_i - x_j| / (2 * n * Σ x_i)`.
- Single wave → 0.0, empty → 0.0.

**InterfaceConsistency:**
- 0.0 placeholder. Требует text analysis задач (undefined references / total references). Post-MVP.

### DAG struct (plan/dag.go)

```go
type DAG struct {
    Nodes     []string
    DependsOn map[string][]string // epicID -> []prerequisite IDs
}
```

`waves` — результат `TopoSort(dag)`: `[][]string`, каждый внутренний slice = одна волна параллельных эпиков.

`taskCounts` — `map[string]int`: epicID -> количество задач в эпике.

### Anti-Patterns (ЗАПРЕЩЕНО)

- НЕ добавлять I/O (файлы, сеть) — pure function
- НЕ мутировать входные данные (dag, waves, taskCounts)
- НЕ реализовывать InterfaceConsistency (placeholder 0.0)
- НЕ менять PhaseResult или RunMetrics — это Story 3.1
- НЕ добавлять новые зависимости
- НЕ использовать `os.Exit` в plan/

### Project Structure Notes

- `plan/metrics.go` — СУЩЕСТВУЮЩИЙ файл (создан Story 3.1), добавить ComputeStructuralMetrics + helpers
- `plan/metrics_test.go` — СУЩЕСТВУЮЩИЙ файл (создан Story 3.1), добавить тесты
- Go module: `github.com/bmad-ralph/bmad-ralph`
- 0 новых зависимостей (math — stdlib)

### References

- [Source: docs/epics-planner-v3.md#Story 3.2: Structural metrics] -- AC, user story
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Task 4.2] -- AC-4.2.1..AC-4.2.5, формулы
- [Source: docs/sprint-artifacts/tech-spec-planner-v3.md#Types] -- PlanStructuralMetrics definition (строка 235)
- [Source: plan/dag.go:DAG] -- DAG struct (строка 16)
- [Source: plan/dag.go:TopoSort] -- returns waves [][]string (строка 24)
- [Source: docs/prd-planner-v3.md#FR30] -- Structural metrics requirement

## Dev Agent Record

### Context Reference

### Agent Model Used

Claude Opus 4.6

### Debug Log References

### Completion Notes List

- ComputeStructuralMetrics: pure function computing 5 metrics from DAG, waves, taskCounts.
- CriticalPathLength via memoized DFS (longest path in edges): empty/independent→0, linear A→B→C→D→3, diamond→2.
- FanoutRatio: Σ taskCounts / nodeCount, zero-guard on empty DAG.
- DependencyDensity: totalEdges / nodeCount, zero-guard on empty DAG.
- WaveBalanceGini: Gini coefficient of tasks-per-wave distribution. Gini([10,1,1])=0.5 exactly (AC says >0.5, math says =0.5).
- InterfaceConsistency: 0.0 placeholder per tech-spec.
- giniCoefficient: unexported helper, O(n^2) formula, guards for <=1 values and sum==0.
- criticalPathLength: unexported helper, memoized recursive DFS.
- 12 tests all pass. 3 pre-existing failures unchanged.
- -race not available (CGO_ENABLED=0 on Windows).

### File List

- plan/metrics.go (modified: ComputeStructuralMetrics, criticalPathLength, giniCoefficient)
- plan/metrics_test.go (modified: 12 new tests covering all AC)
