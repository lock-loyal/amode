PLATFORMS ?= darwin/arm64 linux/amd64 linux/arm64
VERSION   ?= $(shell git describe --tags --always --dirty)
LDFLAGS    = -s -w $(if $(VERSION),-X main.version=$(VERSION))

.PHONY: build install uninstall test dist release clean

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o dist/amode ./cmd/amode

install: build
	install -m 755 dist/amode $(shell go env GOPATH)/bin/amode
	@mkdir -p ~/.amode/modes
	@chmod 700 ~/.amode ~/.amode/modes

uninstall:
	rm -f $(shell go env GOPATH)/bin/amode
	@rm -rf dist
	@echo 已移除 amode 二进制，dist/ 已清理
	@echo 数据保留：~/.amode（模式库、绑定记录）；彻底删除：rm -rf ~/.amode

test:
	go test -timeout 60s ./...

# dist 产出 dist/amode_<版本>_<os>_<arch>.tar.gz 与 checksums.txt，不碰 git。
dist: test
	@case "$(VERSION)" in v[0-9]*.[0-9]*.[0-9]*) ;; *) echo "VERSION 需形如 v0.1.0，当前为 '$(VERSION)'" >&2; exit 1;; esac
	@test -z "$$(git status --porcelain)" || { echo "工作区不干净，先提交" >&2; exit 1; }
	@rm -rf dist && mkdir -p dist
	@for platform in $(PLATFORMS); do \
		os=$${platform%/*}; arch=$${platform#*/}; \
		dir=dist/amode_$(VERSION)_$${os}_$${arch}; \
		mkdir -p $$dir; \
		GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $$dir/amode ./cmd/amode || exit 1; \
		cp LICENSE $$dir/LICENSE || exit 1; \
		tar -C $$dir -czf $$dir.tar.gz amode LICENSE || exit 1; \
		rm -rf $$dir; \
	done
	@cd dist && shasum -a 256 *.tar.gz > checksums.txt && cat checksums.txt

# release 打标、推送、创建 GitHub Release；推送前先 export 代理。
release: dist
	git tag -a $(VERSION) -m $(VERSION)
	git push origin refs/tags/$(VERSION)
	gh release create $(VERSION) dist/*.tar.gz dist/checksums.txt --title $(VERSION) --generate-notes

clean:
	rm -rf dist
