# AGENTS.md

## 版本发布规范

- 本项目通过 **GitHub Release** 触发 GitHub Actions 自动构建并推送多架构 Docker 镜像到 GitHub Container Registry（`ghcr.io`，普通 `git push` 不会触发镜像发布）。
- 发布新版本时，必须确保工作区已全部提交，然后使用内置发版命令：

```bash
# 修订号 +1（如 1.0.0 -> 1.0.1）
pnpm release patch

# 次版本号 +1（如 1.0.0 -> 1.1.0）
pnpm release minor

# 主版本号 +1（如 1.0.0 -> 2.0.0）
pnpm release major

# 或直接指定版本号
pnpm release 1.0.1
```

- 该命令会自动同步更新根目录及 `packages/*` 下的 `package.json` 版本号、提交发布 commit、推送 `master` 与 Git Tag，并创建 GitHub Release 触发 GitHub Container Registry 镜像发布。

## UI 文案规范

- 所有面向最终用户的界面文案、提示信息与报错，必须使用自然、通俗的产品语言，**禁止直接暴露研发、交互设计或底层实现术语**（如 `置灰`、`按钮禁用`、`防抖`、`兜底`、`流水线`、`限频`、`重封装`、`inode`、`Hash`、`I/O`、`Copy-on-Write / Reflink`、`node:sqlite` 等）。
- 表达方式：直接描述对用户的实际效果或限制（例如写「暂不可用」「无法开启此模式」而不是「按钮将被置灰禁用」）。
