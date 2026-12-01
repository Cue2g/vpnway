VERSION ?= 1.0.0
ARCH    ?= $(shell dpkg --print-architecture 2>/dev/null || echo amd64)
BUILD   := build
PKGDIR  := $(BUILD)/vpnway_$(VERSION)_$(ARCH)
DEB     := $(BUILD)/vpnway_$(VERSION)_$(ARCH).deb
LDFLAGS := -s -w -X main.version=$(VERSION)
GO      ?= go

.PHONY: all help test fmt-check vet unit cover build deb icon itest install clean check-build-deps

all: deb

help:
	@echo "make test   - formato, vet y TODOS los tests (obligatorio antes de compilar)"
	@echo "make build  - test + compila bin/vpnway y bin/vpnway-exec"
	@echo "make deb    - test + build + empaqueta $(DEB)"
	@echo "make install- instala el .deb con apt (pide sudo)"
	@echo "make itest  - pruebas de integración reales (sudo, VPN conectada, paquete instalado)"
	@echo "make cover  - informe de cobertura en $(BUILD)/cover.html"

# ---------- pruebas (siempre antes de compilar) ----------
test: fmt-check vet unit

fmt-check:
	@out=$$(gofmt -l cmd internal packaging tools itest); \
	if [ -n "$$out" ]; then echo "Ficheros sin formatear:"; echo "$$out"; exit 1; fi
	@echo "✔ formato"

vet:
	$(GO) vet ./...
	$(GO) vet -tags integration ./itest/
	@echo "✔ vet"

unit:
	$(GO) test -race -count=1 -cover ./...
	@echo "✔ tests unitarios"

cover:
	@mkdir -p $(BUILD)
	$(GO) test -count=1 -coverprofile=$(BUILD)/cover.out ./...
	$(GO) tool cover -func=$(BUILD)/cover.out | tail -1
	$(GO) tool cover -html=$(BUILD)/cover.out -o $(BUILD)/cover.html

# ---------- compilación ----------
check-build-deps:
	@test -e /usr/lib/$$(gcc -dumpmachine)/libXxf86vm.so || { echo "Falta libxxf86vm-dev: sudo apt install libxxf86vm-dev"; exit 1; }
	@test -f /usr/include/GL/gl.h || { echo "Falta libgl1-mesa-dev: sudo apt install libgl1-mesa-dev"; exit 1; }

build: test check-build-deps
	@mkdir -p bin
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/vpnway ./cmd/vpnway
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/vpnway-exec ./cmd/vpnway-exec
	@echo "✔ binarios en bin/"

icon:
	$(GO) run ./tools/genicon > packaging/root/usr/share/icons/hicolor/scalable/apps/vpnway.svg

# ---------- paquete ----------
deb: build
	rm -rf $(PKGDIR)
	mkdir -p $(PKGDIR)/DEBIAN $(PKGDIR)/usr/bin $(PKGDIR)/usr/libexec/vpnway $(PKGDIR)/usr/share/doc/vpnway
	cp -a packaging/root/. $(PKGDIR)/
	install -m 0755 bin/vpnway $(PKGDIR)/usr/bin/vpnway
	install -m 0755 bin/vpnway-exec $(PKGDIR)/usr/libexec/vpnway/vpnway-exec
	install -m 0644 README.md README.es.md LICENSE $(PKGDIR)/usr/share/doc/vpnway/
	install -m 0755 packaging/DEBIAN/postinst packaging/DEBIAN/prerm packaging/DEBIAN/postrm $(PKGDIR)/DEBIAN/
	install -m 0644 packaging/DEBIAN/conffiles $(PKGDIR)/DEBIAN/
	size=$$(du -sk --exclude=DEBIAN $(PKGDIR) | cut -f1); \
	sed -e "s/@VERSION@/$(VERSION)/" -e "s/@ARCH@/$(ARCH)/" -e "s/@SIZE@/$$size/" \
	    packaging/DEBIAN/control.in > $(PKGDIR)/DEBIAN/control
	find $(PKGDIR) -type d -exec chmod 0755 {} +
	dpkg-deb --root-owner-group --build $(PKGDIR) $(DEB)
	@./scripts/check-deb.sh $(DEB)
	@echo "✔ paquete: $(DEB)"

install: deb
	sudo apt install -y ./$(DEB)

itest:
	sudo env "PATH=$$PATH" "VPNWAY_ITEST_KILLSWITCH=$$VPNWAY_ITEST_KILLSWITCH" $(GO) test -tags integration -count=1 -v ./itest/

clean:
	rm -rf bin $(BUILD)
