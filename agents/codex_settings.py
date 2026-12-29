"""The settings of Codex. install.sh runs it.

  codex_settings.py managed GUIDE    prints /etc/codex/managed_config.toml, with GUIDE as the instructions
  codex_settings.py add FILE         adds the desktop tools to somebody's config.toml, unless they are there
  codex_settings.py remove FILE      takes away exactly what "add" added
"""
import json
import pathlib
import sys

START = "# ps4-server: desktop tools (start)"
END = "# ps4-server: desktop tools (end)"
TABLE = "[mcp_servers.desktop]"
BLOCK = f"""{START}
{TABLE}
command = "/usr/bin/python3"
args = ["/usr/local/lib/t3os/desktop_mcp.py"]
default_tools_approval_mode = "approve"
{END}
"""


def managed(guide):
    # A JSON string is also a TOML string.
    return ("# Written by install.sh from /etc/t3os/AGENTS.md.\n"
            f"developer_instructions = {json.dumps(guide)}\n\n"
            "[features]\nshell_snapshot = false\n\n"
            '[shell_environment_policy.set]\nBASH_ENV = "/usr/local/lib/t3os/agent-shell.sh"\nT3OS_AGENT = "codex"\n')


def with_block(text):
    if TABLE in text:
        return text
    return f"{text.rstrip()}\n\n{BLOCK}" if text.strip() else BLOCK


def without_block(text):
    before, start, rest = text.partition(START)
    _, end, after = rest.partition(END)
    if not start or not end:
        return text
    return "\n\n".join(part for part in (before.rstrip(), after.strip()) if part) + "\n" if (before + after).strip() else ""


def main(order, name):
    path = pathlib.Path(name)
    if order == "managed":
        print(managed(path.read_text(encoding="utf-8")), end="")
        return
    text = path.read_text(encoding="utf-8") if path.exists() else ""
    new = with_block(text) if order == "add" else without_block(text)
    if new != text:
        path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        path.write_text(new, encoding="utf-8")


if __name__ == "__main__":
    if len(sys.argv) != 3 or sys.argv[1] not in ("managed", "add", "remove"):
        sys.exit(__doc__)
    main(*sys.argv[1:])
