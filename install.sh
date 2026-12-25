#!/bin/sh
# amode 安装脚本：从 GitHub Releases 下载当前平台发布包，校验后安装。
# 用法：curl -fsSL https://raw.githubusercontent.com/lock-loyal/amode/main/install.sh | sh
# 可用环境变量：AMODE_VERSION 指定版本号，AMODE_INSTALL_DIR 指定安装目录（默认 ~/.local/bin）。
set -eu

REPO=lock-loyal/amode
INSTALL_DIR=${AMODE_INSTALL_DIR:-$HOME/.local/bin}
VERSION=${AMODE_VERSION:-}

say() { printf '%s\n' "$*"; }
die() { printf '错误：%s\n' "$*" >&2; exit 1; }

case "$(uname -s)" in
	Darwin) os=darwin ;;
	Linux) os=linux ;;
	*) die "不支持的系统：$(uname -s)，仅支持 macOS 与 Linux" ;;
esac
case "$(uname -m)" in
	arm64 | aarch64) arch=arm64 ;;
	x86_64 | amd64) arch=amd64 ;;
	*) die "不支持的架构：$(uname -m)" ;;
esac
[ "$os/$arch" = darwin/amd64 ] && die "未提供 darwin/amd64 发布包，支持 darwin/arm64、linux/amd64、linux/arm64"

if command -v curl >/dev/null 2>&1; then
	DL=curl
elif command -v wget >/dev/null 2>&1; then
	DL=wget
else
	die "需要 curl 或 wget 下载发布包"
fi

fetch() {
	if [ "$DL" = curl ]; then
		curl -fsSL --retry 2 -o "$2" "$1"
	else
		wget -q -O "$2" "$1"
	fi
}

if [ -z "$VERSION" ]; then
	if [ "$DL" = curl ]; then
		url=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest") || die "无法获取最新版本"
		VERSION=${url##*/}
	else
		VERSION=$(wget -qO- "https://api.github.com/repos/$REPO/releases/latest" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -1)
	fi
	[ -n "$VERSION" ] && [ "$VERSION" != latest ] || die "无法获取最新版本，可用 AMODE_VERSION 指定"
fi

if command -v sha256sum >/dev/null 2>&1; then
	SHACHECK="sha256sum -c -"
elif command -v shasum >/dev/null 2>&1; then
	SHACHECK="shasum -a 256 -c -"
else
	die "需要 sha256sum 或 shasum 校验下载内容"
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM

tarball="amode_${VERSION}_${os}_${arch}.tar.gz"
base="https://github.com/$REPO/releases/download/$VERSION"
fetch "$base/$tarball" "$tmp/$tarball" || die "下载失败：$base/$tarball"
fetch "$base/checksums.txt" "$tmp/checksums.txt" || die "下载校验和失败：$base/checksums.txt"

line=$(grep -F "  $tarball" "$tmp/checksums.txt" || true)
[ -n "$line" ] || die "校验和中缺少 $tarball"
printf '%s\n' "$line" | (cd "$tmp" && $SHACHECK) >/dev/null || die "SHA-256 校验失败：$tarball"

tar -xzf "$tmp/$tarball" -C "$tmp" || die "解压失败：$tarball"
[ -f "$tmp/amode" ] || die "压缩包内缺少 amode"

mkdir -p "$INSTALL_DIR"
install -m 755 "$tmp/amode" "$INSTALL_DIR/amode"
mkdir -p "$HOME/.amode/modes"
chmod 700 "$HOME/.amode" "$HOME/.amode/modes"

say "已安装 amode $VERSION 到 $INSTALL_DIR/amode"
case ":$PATH:" in
	*":$INSTALL_DIR:"*) ;;
	*) say "提示：$INSTALL_DIR 不在 PATH 中，在 shell 配置中加入 export PATH=\"$INSTALL_DIR:\$PATH\"" ;;
esac
say "已创建 ~/.amode/modes；执行 amode init <模式名> 创建模式"
