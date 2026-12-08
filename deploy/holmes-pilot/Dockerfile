ARG HOLMES_BASE_IMAGE=robustadev/holmes:0.48.0@sha256:49cfe53bebee2d4c956846d00d448b11c37e47a661f0e12667abaf8529693eba
FROM ${HOLMES_BASE_IMAGE}
COPY wiki_answer.py /app/holmes/core/wiki_answer.py
# Register the routes on the real Holmes FastAPI app so the existing middleware applies.
RUN python3 -c 'from pathlib import Path; p = Path("/app/server.py"); source = p.read_text(); anchor = "init_checks_app(app, config)"; assert source.count(anchor) == 1; p.write_text(source.replace(anchor, "from holmes.core.wiki_answer import register_wiki_routes\n\nregister_wiki_routes(app, config, HOLMES_API_KEY)\n" + anchor))'
