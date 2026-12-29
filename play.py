"""Launch the terminal client against next-server, without Godot."""
import argparse
from contextlib import contextmanager
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
NEXT = HERE.parent / "yggdrasil" / "next"


def run(args):
    go = os.getenv("GO_BIN") or shutil.which("go") or Path.home()/".local/opt/go/bin/go"
    if not args.verify and not (sys.stdin.isatty() and sys.stdout.isatty()):
        raise SystemExit("需要交互式终端。自动检查请使用 --verify")
    with tempfile.TemporaryDirectory(prefix="next-cui-") as tmp:
        work = Path(tmp)
        suffix = ".exe" if os.name == "nt" else ""
        client = work / ("cui" + suffix)
        server = work / ("next-server" + suffix)

        def build(out, directory, package):
            subprocess.run([go, "build", "-mod=readonly", "-o", out, package],
                           cwd=directory, check=True)

        if not args.verify:
            build(client, HERE, ".")
        if args.server:
            return subprocess.call([client, "-server", args.server], cwd=HERE)
        build(server, NEXT/"src/server", "./cmd/next-server")
        world = work / "world"
        if args.save:
            data = os.getenv("XDG_DATA_HOME") or Path.home()/".local/share"
            base = Path(data).resolve() / "yggdrasil/cui"
            base.mkdir(mode=0o700, parents=True, exist_ok=True)
            world = base / "world"
            print("本机存档", world, flush=True)
        with local_server(server, world) as addr:
            if not args.verify:
                mode = "save" if args.save else "demo"
                return subprocess.call([client, "-server", addr, "-mode", mode], cwd=HERE)
            tests = [go, "test", "-mod=readonly", "-count=1", "-v"]
            env = dict(os.environ, CUI_TEST_ADDR=addr)
            result = subprocess.call(tests + ["-skip", "^TestRestart$", "."], cwd=HERE, env=env)
            if result:
                return result

        with local_server(server, world) as addr:
            env["CUI_TEST_ADDR"] = addr
            return subprocess.call(tests + ["-run", "^TestRestart$", "."], cwd=HERE, env=env)


@contextmanager
def local_server(server, world):
    command = [server, "-listen", "127.0.0.1:0", "-savedb", world,
               "-terrain3d", NEXT/"settings/terrain3d/royalia.json"]
    if not world.exists():
        command.append("-init")
    elif not all((world/name).is_file() for name in ("world.sqlite", "next.root")):
        raise SystemExit(f"存档不完整，请先检查 {world}")
    with subprocess.Popen(command, cwd=NEXT, stderr=subprocess.PIPE,
                          text=True, encoding="utf-8") as proc:
        try:
            line = proc.stderr.readline()
            addr = re.search(r"听=(127\.0\.0\.1:\d+)", line)
            if not addr:
                raise SystemExit(line or "服务端未启动")
            yield addr[1]
        finally:
            proc.terminate()
            try:
                proc.wait(timeout=4)
            except subprocess.TimeoutExpired:
                proc.kill()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    group = parser.add_mutually_exclusive_group()
    group.add_argument("--server", metavar="HOST:PORT", help="连接已有 next-server")
    group.add_argument("--save", action="store_true", help="独立本机存档")
    group.add_argument("--verify", action="store_true", help="在独立临时世界运行测试")
    try:
        sys.exit(run(parser.parse_args()))
    except KeyboardInterrupt:
        sys.exit(130)
