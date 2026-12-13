# S2：编辑模型（规格）

状态：**已批准**（负责人授权由实现方定稿，2026-12-14）。依据：[slices.md](slices.md)（S2 一节）、完整的 [design.md](design.md)（重点是 §8、§13.2），以及 [editor-demo.html](editor-demo.html) 的 `resolve`、`applyDrop`、`moveSel`、`delSel`、`dupSel` 这几个函数，它们是行为参考。在 S1 的基础上做（会用到 `spec.Ref` 和指令目录）。

## 做完后能做到什么

- `internal/rpa/edit` 完成。编辑器（S3、S4）和助手工具改流程，都只通过这个包。
- 所有函数都是纯函数：输入一个 `spec.Flow`，返回一个新的 Flow，不修改传入的值。
- design.md §8.2 落点表的每一行、§8.3 和 §8.4 的每一个操作，都有对应的测试用例。

## API

```go
// outline.go
type LineKind int // LineTrigger, LinePreflight, LinePrecheck, LineStep, LineGoal, LineMessage, LineAction, LineOp, LineVerify, LineTeardown
type Line struct {
	Kind  LineKind
	Ref   spec.Ref // LineTrigger / LineTeardown 的 Section 分别是 flow / teardown，下标都为 -1
	Depth int
	Drag  bool     // 这一行能不能拖动
}
type Folds map[string]bool // 键是步骤 ID；"#preflight" 和 "#teardown" 是两个分组
func Outline(f spec.Flow, folds Folds) []Line

// item.go
type ItemKind int // ItemStep, ItemOp, ItemCheck
type Item struct {
	Kind  ItemKind
	From  *spec.Ref   // 不为空表示移动已有的项；为空表示新建
	Step  *spec.Step  // 新建步骤
	Op    *spec.Op    // 新建操作
	Check *spec.Check // 新建检查
}
func NewItem(c spec.Command) Item // 从指令目录新建；步骤类指令生成带新 ID 的 Step

// drop.go
type TargetKind int // TargetOps（插进已有操作组）、TargetNewGroup（新建操作组）、TargetStep、TargetChecks、TargetPrechecks
type Target struct {
	Kind    TargetKind
	Section spec.Section // steps / teardown
	Step    int          // TargetOps / TargetChecks：哪一步；TargetNewGroup / TargetStep：插在第几个位置
	Index   int          // TargetOps / TargetChecks / TargetPrechecks：插在第几个位置
}
func Resolve(f spec.Flow, it Item, at Line, lower bool) (Target, bool)
func (t Target) Anchor(f spec.Flow, lines []Line) (line int, after bool, depth int) // 告诉 UI 插入线画在哪一行的上方还是下方、缩进几层
func Drop(f spec.Flow, it Item, t Target) (spec.Flow, spec.Ref)                   // 返回之后应该选中的项

// ops.go
func InsertAfter(f spec.Flow, it Item, at Line) (spec.Flow, spec.Ref, bool) // 等于 Resolve(lower=true) 再 Drop
func Duplicate(f spec.Flow, r spec.Ref) (spec.Flow, spec.Ref)
func Delete(f spec.Flow, r spec.Ref) (spec.Flow, spec.Ref) // 返回删除后应该选中的、离原位置最近的一项
func Nudge(f spec.Flow, r spec.Ref, delta int) (spec.Flow, spec.Ref, bool)
func UpdateStep(f spec.Flow, r spec.Ref, fn func(*spec.Step)) spec.Flow
func UpdateOp(f spec.Flow, r spec.Ref, fn func(*spec.Op)) spec.Flow
func UpdateCheck(f spec.Flow, r spec.Ref, fn func(*spec.Check)) spec.Flow // 包括开始前的检查
func NewStepID(f spec.Flow, k spec.Kind) string

// history.go
type History struct{ /* undo、redo 两个栈，上限 100 */ }
func (h *History) Push(before spec.Flow)          // 结构性的修改，每次各算一步
func (h *History) Typing(before spec.Flow, key string) // 同一个 key（字段）连续输入，只记一次；换了 key 或者调用了 Settle，就开始新的一步
func (h *History) Settle()
func (h *History) Undo(cur spec.Flow) (spec.Flow, bool)
func (h *History) Redo(cur spec.Flow) (spec.Flow, bool)
```

design.md §8.3 里的 `Set(flow, ref, field, value)` 改为三个按类型区分的 `Update*` 函数：属性面板直接修改字段，类型安全，不需要用反射（D12）。

## 规则

- 落点完全按 design.md §8.2 的表。
- 一个操作组的操作被移空、并且没有完成标志时，删除这个组。
- 往折叠着的步骤里放东西，这一步会自动展开：`Drop` 不知道折叠状态，所以由 UI 调用 `Unfold(folds, ref)` 完成（在 `outline.go` 里提供）。
- 新建的操作组标题为空，UI 显示为「操作组」。
- `Nudge`：
  - 操作在组内上下移；到了组的边界，跳进相邻的操作组，跳过中间的 AI 步骤和交给我；没有相邻的操作组就返回 false。
  - 检查在所属步骤内移动。
  - 步骤在所在的分组（主流程或收尾）内移动。
  - 开始前的检查在开始前检查内移动。
- 删除 `LineGoal` / `LineMessage` / `LineAction` 这几种行，等于删除整个步骤。

## 测试

- `outline_test.go`：每种行都会出现；折叠后子行不出现；深度正确（收尾的步骤深度是 1，下面的子行是 2）。
- `drop_test.go`：design.md §8.2 表里每一行一个子测试；`Anchor` 对每种 `TargetKind` 给出的位置正确；同一组内往下移动时，下标会因为先删除而减一，结果要对。
- `ops_test.go`：复制、删除、`Nudge` 跨组、删除之后选中的项、删到组空时组被删除。
- `history_test.go`：撤销、重做；同一字段连续输入合并成一步；`Settle` 之后开始新的一步；超过 100 步时最早的被丢弃。

## 其他

- `rpa/ext` 的 `rpa_promote_step` 改为用 `edit.Drop` 写入新的操作组。
- 提交信息：`feat(rpa): add edit model for the flow editor`。
