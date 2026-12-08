"""Test the Wiki route and completion boundary without an external model."""
import os
import sys
import unittest
from pathlib import Path
from types import ModuleType, SimpleNamespace
from unittest.mock import AsyncMock, patch

from fastapi import FastAPI
from fastapi.testclient import TestClient
from pydantic import SecretStr

if os.getenv("WIKI_USE_IMAGE_MODULE") == "1":
    from holmes.core import wiki_answer
else:
    sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "deploy" / "holmes-pilot"))
    import wiki_answer


class WikiRoutesTest(unittest.TestCase):
    def setUp(self):
        self.entry = SimpleNamespace(
            model="openai/wiki-model",
            model_extra={
                "temperature": 0.1,
                "tools": [{"type": "unexpected"}],
                "extra_body": {"tools": [{"type": "unexpected"}]},
                "messages": [{"role": "system", "content": "diagnostic context"}],
                "fallbacks": ["other-model"],
            },
            custom_args={},
            api_key=SecretStr("fixture"),
            is_robusta_model=False,
            api_base="https://model.example/v1",
            base_url=None,
            api_version=None,
        )
        registry = SimpleNamespace(_loaded_model=lambda alias: self.entry if alias == "fast" else None)
        self.config = SimpleNamespace(llm_model_registry=registry, api_base=None, api_version=None)
        self.payload = {
            "model": "fast",
            "evidence": {
                "question": "PVC Pending？",
                "priorQuestions": None,
                "wikiEvidence": [
                    {"key": "K1", "knowledgeId": "doc", "title": "手册", "revision": 1,
                     "section": "checks", "excerpt": "检查 StorageClass"},
                ],
            },
        }
        app = FastAPI()
        wiki_answer.register_wiki_routes(app, self.config, "fixture-service-key")
        self.http = TestClient(app)

        llm = ModuleType("holmes.core.llm")
        llm.AZURE_AD_TOKEN_AUTH = False
        llm.get_azure_ad_token = lambda: None
        llm._robusta_litellm_name = lambda value: value
        llm.resolve_model_limits = lambda *args: SimpleNamespace(max_output_tokens=4096)
        self.choice = SimpleNamespace(finish_reason="stop", message=SimpleNamespace(
            content='{"answer":"检查 StorageClass","citations":["K1"]}', tool_calls=None,
        ))
        self.completion = AsyncMock(return_value=SimpleNamespace(choices=[self.choice]))
        litellm = ModuleType("litellm")
        litellm.acompletion = self.completion
        modules = patch.dict(sys.modules, {"litellm": litellm, "holmes.core.llm": llm})
        modules.start()
        self.addCleanup(modules.stop)

    def test_text_completion_uses_exact_alias_and_only_authorized_payload(self):
        capability = self.http.get("/api/wiki/capabilities")
        self.assertEqual(capability.json(), {"version": 1, "textOnly": True})
        response = self.http.post("/api/wiki/answer", json=self.payload)
        self.assertEqual(response.status_code, 200, response.text)
        self.assertEqual(response.json()["analysis"], self.choice.message.content)
        sent = self.completion.call_args.kwargs
        self.assertEqual(sent["model"], "openai/wiki-model")
        self.assertEqual(sent["temperature"], 0.1)
        self.assertTrue(sent["no-log"])
        self.assertEqual([message["role"] for message in sent["messages"]], ["system", "user"])
        self.assertIn("检查 StorageClass", sent["messages"][1]["content"])
        self.assertTrue({"tools", "tool_choice", "extra_body", "fallbacks"}.isdisjoint(sent))

    def test_unknown_oversized_and_untrusted_fields_do_not_reach_provider(self):
        response = self.http.post("/api/wiki/answer", json={**self.payload, "model": "missing"})
        self.assertEqual(response.status_code, 409)
        response = self.http.post("/api/wiki/answer", json={**self.payload, "tools": ["private"]})
        self.assertEqual(response.json(), {"detail": "Invalid Wiki request"})
        response = self.http.post("/api/wiki/answer", content=b"x" * (wiki_answer.MAX_BODY + 1))
        self.assertEqual(response.status_code, 413)
        self.completion.assert_not_awaited()

    def test_provider_tool_call_and_truncation_are_rejected(self):
        for reason, calls in (("stop", ["unexpected"]), ("length", None)):
            with self.subTest(reason=reason, calls=calls):
                self.choice.finish_reason = reason
                self.choice.message.tool_calls = calls
                response = self.http.post("/api/wiki/answer", json=self.payload)
                self.assertEqual(response.status_code, 502)
                self.assertNotIn("unexpected", response.text)

    def test_service_without_configured_auth_refuses_requests(self):
        app = FastAPI()
        wiki_answer.register_wiki_routes(app, self.config, "")
        http = TestClient(app)
        self.assertEqual(http.get("/api/wiki/capabilities").status_code, 503)
        self.assertEqual(http.post("/api/wiki/answer", json=self.payload).status_code, 503)
        self.completion.assert_not_awaited()


if __name__ == "__main__":
    unittest.main()
