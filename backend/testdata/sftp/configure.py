"""为 Compose 烟测写入由部署者预置的合成授权条目。"""

import argparse
import ipaddress
import json
from pathlib import Path
import shutil


def configure(directory: Path, address: str) -> None:
    host = ipaddress.IPv4Address(address)
    keys = directory / "keys"
    sources = directory / "sources"
    sources.mkdir(exist_ok=True)
    for origin, target in (("host.pub", "host.pub"), ("client", "client")):
        destination = sources / target
        shutil.copyfile(keys / origin, destination)
        # 烟测密钥仅存在受限临时目录中，允许容器中的非 root 服务读取。
        destination.chmod(0o644)
    (sources / "sources.json").write_text(
        json.dumps([{
            "ref": "synthetic-source", "label": "合成 SSH 来源",
            "address": f"{host}:2222", "user": "fixture",
            "log_path": "/export/ssh.log", "generation_path": "/export/generation",
            "host_key_file": "host.pub", "private_key_file": "client",
        }], ensure_ascii=False),
        encoding="utf-8",
    )


if __name__ == "__main__":
    cli = argparse.ArgumentParser()
    cli.add_argument("directory", type=Path)
    cli.add_argument("address")
    args = cli.parse_args()
    configure(args.directory, args.address)
