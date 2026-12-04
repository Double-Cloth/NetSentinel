"""发布核验的本地边界测试。"""

import hashlib
import tempfile
import unittest
from pathlib import Path

from verify_release import verify_assets, verify_compose


class VerifyReleaseTests(unittest.TestCase):
    def test_assets_and_checksum_list(self):
        with tempfile.TemporaryDirectory() as temporary:
            directory = Path(temporary)
            content = {
                "compose.release.yml": b"services: {}\n",
                "images.tar.gz": b"synthetic image archive",
            }
            expected = {name: hashlib.sha256(data).hexdigest() for name, data in content.items()}
            sums = "".join(f"{digest}  {name}\n" for name, digest in expected.items()).encode()
            content["SHA256SUMS"] = sums
            expected["SHA256SUMS"] = hashlib.sha256(sums).hexdigest()
            for name, data in content.items():
                (directory / name).write_bytes(data)
            self.assertEqual(verify_assets(directory, expected), expected)
            (directory / "images.tar.gz").write_bytes(b"damaged")
            with self.assertRaisesRegex(ValueError, "摘要不符"):
                verify_assets(directory, expected)

    def test_compose_image_mismatch(self):
        images = {"api": {"tag": "api:release"}, "web": {"tag": "web:release"}}
        config = {"services": {
            "api": {"image": "api:release"},
            "migrate": {"image": "api:release"},
            "web": {"image": "web:other"},
        }}
        with self.assertRaisesRegex(ValueError, "web 镜像标签"):
            verify_compose(config, images)


if __name__ == "__main__":
    unittest.main()
