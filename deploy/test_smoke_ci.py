import json
import unittest
from email import policy
from email.parser import BytesParser
from unittest.mock import patch

from smoke_ci import web_origin
from smoke_release import dataset_request


class SmokeTargetTests(unittest.TestCase):
    def test_repeat_upload_preserves_original_bytes(self):
        origin = "http://127.0.0.1:18680"
        raw = "首行\r\n次行\n无尾换行".encode()
        args = (origin, "csrf", "nginx_combined", "lab", raw)
        upload = dataset_request(*args, filename="fixture.log", boundary="repeat")
        retry = dataset_request(*args, filename="fixture.log", boundary="repeat")
        self.assertEqual(upload.data, retry.data)
        self.assertEqual(upload.full_url, origin + "/api/v1/datasets")
        self.assertEqual(upload.get_header("Origin"), origin)
        self.assertEqual(upload.get_header("X-csrf-token"), "csrf")
        header = "Content-Type: " + upload.get_header("Content-type") + "\r\n\r\n"
        message = BytesParser(policy=policy.default).parsebytes(header.encode() + upload.data)
        config, log = message.iter_parts()
        self.assertEqual(config.get_param("name", header="content-disposition"), "config")
        self.assertEqual(json.loads(config.get_payload(decode=True)), {"format": "nginx_combined", "source_host": "lab"})
        self.assertEqual(log.get_param("name", header="content-disposition"), "file")
        self.assertEqual(log.get_filename(), "fixture.log")
        self.assertEqual(log.get_payload(decode=True), raw)

    @patch("smoke_ci.subprocess.check_output")
    def test_use_isolated_web_mapping(self, output):
        output.return_value = "127.0.0.1:18680\n"
        self.assertEqual(web_origin(), "http://127.0.0.1:18680")
        self.assertEqual(output.call_args.args[0], ["docker", "compose", "port", "web", "8080"])

    @patch("smoke_ci.subprocess.check_output")
    def test_reject_ambiguous_or_external_target(self, output):
        for target in ("", "0.0.0.0:8088", "127.0.0.1:0", "127.0.0.1:65536",
                       "127.0.0.1:8088\n127.0.0.1:8089", "127.0.0.1:8088/path"):
            with self.subTest(target=target), self.assertRaises(RuntimeError):
                output.return_value = target
                web_origin()
