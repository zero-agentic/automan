# S4：编辑器——拖拽和键盘（规格）

状态：**已批准**（负责人授权由实现方定稿，2026-12-14）。依据：[slices.md](slices.md)（S4 一节）、完整的 [design.md](design.md)（重点是 §8.2、§13.2），以及 [editor-demo.html](editor-demo.html) 里的拖拽、命令面板、键盘、右键菜单。在 S3 的基础上做。

## 做完后能做到什么

demo 里的全部交互，在桌面端都能用：

- 从指令库拖进列表；
- 拖动行：操作可以跨操作组移动，步骤连同下面的行一起移动，检查可以跨步骤移动；
- 拖动时有缩进对齐的插入线；新建操作组时，线上标出「新建操作组」；
- 拖到列表上下边缘时自动滚动；按 Esc 取消；
- 可以搜索的命令面板；
- 右键菜单，每项标出快捷键；
- design.md §13.2 键盘表的每一项。

## 实现

| 文件 | 内容 |
|---|---|
| `rpa_drag.go` | 指令库的每一项和每一行能拖动的行都调用 `Element.Drag(edit.Item)`；列表容器调用 `OnDragMove[edit.Item]`：根据指针位置找到悬停的行和上下半，调用 `edit.Resolve`，再用 `Target.Anchor` 画出插入线；`OnDrop[edit.Item]` 调用 `edit.Drop`，并 `History.Push`、调用 `Unfold`；`OnDragOver` 离开列表时隐藏插入线；离边缘 36px 以内时自动滚动 |
| `rpa_palette.go` | 命令面板：在某一行的下方弹出；有一个搜索框，下面是按分组排列的指令；↑ ↓ 选择，⏎ 插入，Esc 关闭。替换 S3 里的简化菜单。打开方式：点某一行的 ＋，或按 ⇧⏎ |
| `rpa_context.go` | 右键菜单：在下方添加、添加 / 修改条件（只有操作才有）、上移、下移、复制、删除。只有可以移动的行才显示移动这几项 |
| `rpa_keys.go` | 列表获得焦点时的键盘操作，见 design.md §13.2 键盘表；输入框里不拦截这些键，只有 Esc 例外，用来回到列表 |

## 定下 design.md §13.2 的「待决定」（拖动浮层）

先查 MyGo 有没有自定义拖动预览的接口，比如 `DragImage`、`DragPreview`，或者 `Drag` 的选项：

- **有**：浮层用 demo 里的样式：图标、名称，拖动步骤时再加「+N 行」。
- **没有**：用 MyGo 默认的「元素副本」。

把结论作为 D17 写进 decisions.md，同时删掉 design.md 里对应的「待决定」块和 §17 里的那一行。

## 测试

- `rpa_editor_test.go` 增加：
  - 键盘：⌥↓ 在组内移动；⌘D 复制；⌫ 删除后能撤销；⌘Z / ⇧⌘Z；← → 折叠和展开；
  - 命令面板：输入「长按」后按 ⏎，插入一条长按；
  - 右键菜单：「添加条件」后，焦点落在条件输入框上；
  - 拖放：如果 MyGo 的 tester 能模拟拖动，就测「指令库拖到 AI 步骤上 → 新建操作组」和「跨组移动操作」；不能模拟的话，在 S2 的测试已经覆盖落点逻辑的前提下，至少验证 `OnDrop` 的处理函数在收到 `edit.Item` 和 `Target` 后，Flow 的结果正确。
- `rpa_shots_test.go`：拖动中（如果 tester 能截到）、命令面板、右键菜单，浅色和深色各一套。

## 其他

- 提交信息：`feat(rpa): add drag and drop, palette and shortcuts to the flow editor`。
