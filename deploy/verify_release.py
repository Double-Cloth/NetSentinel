"""核对发布附件、源码、Compose 配置和实际运行镜像。"""

import argparse
import hashlib
import json
import subprocess
import sys
from pathlib import Path


def require(condition, message):
    if not condition:
        raise ValueError(message)


def command(*args):
    result = subprocess.run(args, check=True, capture_output=True, text=True)
    return result.stdout.strip()


def digest_file(path):
    digest = hashlib.sha256()
    with path.open("rb") as source:
        for block in iter(lambda: source.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def verify_assets(directory, expected):
    require(set(expected) == {
        "compose.release.yml", "SHA256SUMS",
        next((name for name in expected if name.endswith(".tar.gz")), None),
    }, "发布附件清单必须包含 Compose、SHA256SUMS 和一个镜像归档")
    actual = {}
    for name, wanted in expected.items():
        require(name == Path(name).name and len(wanted) == 64, f"附件清单无效: {name}")
        file = directory / name
        require(file.is_file(), f"缺少发布附件: {name}")
        actual[name] = digest_file(file)
        require(actual[name] == wanted, f"发布附件摘要不符: {name}")
    sums = {}
    for line in (directory / "SHA256SUMS").read_text(encoding="utf-8").splitlines():
        digest, separator, name = line.partition("  ")
        require(separator and len(digest) == 64 and name not in sums, "SHA256SUMS 格式无效")
        sums[name] = digest
    require(sums == {name: digest for name, digest in expected.items() if name != "SHA256SUMS"},
            "SHA256SUMS 与发布清单不一致")
    return actual


def verify_compose(config, images):
    services = config["services"]
    for service, image in (("api", "api"), ("migrate", "api"), ("web", "web")):
        require(services[service].get("image") == images[image]["tag"],
                f"Compose {service} 镜像标签与发布清单不一致")


def inspect_images(images, platform):
    inspected = {}
    os_name, architecture = platform.split("/", 1)
    for name, expected in images.items():
        image = json.loads(command("docker", "image", "inspect", expected["tag"]))[0]
        descriptor = image.get("Descriptor") or {}
        require(descriptor.get("digest") == expected["digest"],
                f"{name} 镜像 manifest 摘要不符")
        require(image["Os"] == os_name and image["Architecture"] == architecture,
                f"{name} 镜像平台不符")
        inspected[name] = {"tag": expected["tag"], "digest": descriptor["digest"], "image_id": image["Id"]}
    return inspected


def verify_containers(compose_args, inspected):
    containers = {}
    for service, image in (("api", "api"), ("migrate", "api"), ("web", "web")):
        ids = command(*compose_args, "ps", "-a", "-q", service).splitlines()
        require(len(ids) == 1, f"{service} 应恰有一个 Compose 容器")
        container = json.loads(command("docker", "inspect", ids[0]))[0]
        require(container["Image"] == inspected[image]["image_id"],
                f"运行中的 {service} 与发布镜像内容不一致")
        status = container["State"]["Status"]
        if service == "migrate":
            require(status == "exited" and container["State"]["ExitCode"] == 0,
                    "迁移容器未成功结束")
        else:
            require(status == "running", f"{service} 未运行")
        containers[service] = {"id": ids[0], "image_id": container["Image"], "status": status}
    return containers


def verify(args):
    manifest = json.loads(args.manifest.read_text(encoding="utf-8"))
    require(manifest["schema"] == 1, "不支持的发布清单版本")
    source_commit = command("git", "-C", str(args.source), "rev-parse", "HEAD")
    require(source_commit == manifest["source_commit"], "源码提交与发布清单不一致")
    require(command("git", "-C", str(args.source), "status", "--porcelain", "--untracked-files=no") == "",
            "源码检出含未提交修改")
    assets = verify_assets(args.assets, manifest["assets"])
    archive = next(name for name in assets if name.endswith(".tar.gz"))
    if args.load:
        command("docker", "load", "--input", str(args.assets / archive))
    compose_args = (
        "docker", "compose", "-p", args.project,
        "-f", str(args.source / "compose.yml"),
        "-f", str(args.assets / "compose.release.yml"),
    )
    config = json.loads(command(*compose_args, "config", "--format", "json"))
    verify_compose(config, manifest["images"])
    images = inspect_images(manifest["images"], manifest["platform"])
    report = {
        "release": manifest["release"], "source_commit": source_commit,
        "assets": assets, "images": images,
    }
    if args.running:
        report["containers"] = verify_containers(compose_args, images)
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--manifest", type=Path, required=True)
    parser.add_argument("--assets", type=Path, required=True)
    parser.add_argument("--source", type=Path, required=True)
    parser.add_argument("--project", required=True)
    parser.add_argument("--load", action="store_true", help="校验附件后将镜像归档导入 Docker")
    parser.add_argument("--running", action="store_true", help="核对三个 Compose 容器实际使用的镜像")
    parser.add_argument("--output", type=Path, help="将不含凭据的 JSON 记录写到指定路径")
    args = parser.parse_args()
    try:
        report = verify(args)
        rendered = json.dumps(report, ensure_ascii=False, indent=2) + "\n"
        if args.output:
            args.output.write_text(rendered, encoding="utf-8")
        print(rendered, end="")
    except (ValueError, OSError, subprocess.CalledProcessError, KeyError) as error:
        print(f"发布核验失败: {error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
