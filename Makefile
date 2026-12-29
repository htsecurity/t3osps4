# make test: everything that can run on any computer with Go 1.26, Python 3 and curl. It changes nothing outside temporary folders. Where there is Chrome (or CHROME says where), it also touches the statistics page.
# make lint: the same checks as CI. SHELLCHECK can be another way to run it, such as "uvx --from shellcheck-py shellcheck".
# make test-kernel: the disk guard and the screens' key against a real Linux. It needs root, and creates its own small disks and screen.
# make example: the panel on this computer with an invented console behind it, to look at its pages. It needs Go.
.PHONY: test lint test-kernel example
SHELLCHECK ?= shellcheck
# The programs that start with a shell, and the pieces that say which shell they are for.
SHELL_FILES = $(shell git grep -lE '^.!/(usr/)?bin/(env )?(ba)?sh$$|^. shellcheck shell=' -- ':!Makefile')

test:
	cd server/panel && go test ./...
	python3 -m unittest discover -s tests -t .

lint:
	cd server/panel && test -z "$$(gofmt -l .)" && go vet ./...
	$(SHELLCHECK) $(SHELL_FILES)

example:
	python3 -m tests.example_console

test-kernel:
	sudo PS4_KERNEL_TESTS=1 python3 -m unittest tests.test_disk_guard_kernel tests.test_screens_kernel
