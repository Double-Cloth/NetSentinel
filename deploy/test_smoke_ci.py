import unittest
from unittest.mock import patch

from smoke_ci import web_origin


class SmokeTargetTests(unittest.TestCase):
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
