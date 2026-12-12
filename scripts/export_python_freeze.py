"""Create a legacy database and behavior sample from commit 92465fd.

Run with PYTHONPATH pointing at a git archive of that commit's course_platform
package and storage.py. The output is the real SQLAlchemy and agent schema,
populated with one learner archive. It is not a copy of anyone's private data.
"""

from __future__ import annotations

import hashlib
import json
import sys
import time
from datetime import datetime, timezone
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "testdata" / "legacy" / "python-92465fd"
SOURCE_COMMIT = "92465fd"


def main() -> None:
    freeze = Path(sys.argv[1]).resolve() if len(sys.argv) > 1 else None
    if freeze is None or not (freeze / "course_platform").is_dir():
        raise SystemExit("usage: PYTHONPATH=<92465fd archive> python scripts/export_python_freeze.py <archive>")
    sys.path.insert(0, str(freeze))
    OUT.mkdir(parents=True, exist_ok=True)
    for stale in OUT.glob("*"):
        if stale.is_file():
            stale.unlink()
    behavior = export_behavior()
    (ROOT / "testdata" / "golden" / "python_behavior.json").write_text(
        json.dumps(behavior, ensure_ascii=False, indent=2) + "\n",
        encoding="utf-8",
    )
    export_agent()
    export_course()
    print(f"wrote {OUT}")


def export_behavior() -> dict:
    from course_platform.grading import grade_response
    from course_platform.mastery import (
        build_learning_path,
        classify_mastery,
        guess_probability,
        update_bkt,
    )

    bkt_cases = []
    for prior, correct, guess, weight in (
        (0.20, True, 0.25, 1.0),
        (0.20, False, 0.25, 1.0),
        (0.50, True, 0.50, 0.5),
        (0.90, True, 0.05, 0.79),
        (0.65, False, 0.05, 1.0),
    ):
        bkt_cases.append(
            {
                "prior": prior,
                "correct": correct,
                "guess": guess,
                "weight": weight,
                "python": update_bkt(prior, correct=correct, guess=guess, evidence_weight=weight),
            }
        )
    guesses = [
        {"item_type": item_type, "option_count": count, "python": guess_probability(item_type, count)}
        for item_type, count in (
            ("true_false", 2),
            ("single_choice", 4),
            ("multiple_choice", 4),
            ("numeric", 0),
            ("short_answer", 0),
            ("unknown", 0),
        )
    ]
    classes = [
        {"probability": probability, "python": classify_mastery(probability)}
        for probability in (0.96, 0.90, 0.65, 0.649, 0.20)
    ]
    slides = [
        {"id": "page-keep", "concept_ids": ["concept-rate"], "layout": "content"},
        {"id": "page-skip", "concept_ids": ["concept-grad"], "layout": "content"},
        {"id": "page-mixed", "concept_ids": ["concept-grad", "concept-rate"], "layout": "content"},
    ]
    path = build_learning_path(slides, {"concept-grad": 0.97, "concept-rate": 0.40})
    grades = []
    samples = [
        ("single_choice", {"value": "B"}, {"value": "B"}, {}),
        ("single_choice", {"value": "A"}, {"value": "B"}, {}),
        ("true_false", {"value": True}, {"value": False}, {}),
        ("multiple_choice", {"values": ["A", "C"]}, {"value": ["C", "A"]}, {}),
        ("numeric", {"value": 0.25}, {"value": 0.2500001}, {"tolerance": 0.001}),
        (
            "short_answer",
            {"reference": "负梯度用于减小损失"},
            {"value": "负梯度用于减小损失并且学习率控制步长"},
            {"required_keywords": ["负梯度", "学习率"], "minimum_matches": 2},
        ),
    ]
    for item_type, answer, response, rubric in samples:
        graded = grade_response(
            {"item_type": item_type, "answer": answer, "rubric": rubric, "rationale": "because"},
            response,
        )
        grades.append(
            {
                "item_type": item_type,
                "answer": answer,
                "response": response,
                "rubric": rubric,
                "python": {
                    "score": graded.score,
                    "correct": graded.correct,
                    "confidence": graded.confidence,
                },
            }
        )
    return {
        "source_commit": SOURCE_COMMIT,
        "intentional_differences": [
            "Go skips a concept only when probability is at least 0.90 and evidence_count is at least 2. Python classify_mastery uses probability alone.",
            "Go grades short answers by normalized exact match. Python uses keyword coverage, token overlap, and a 0.75 score cutoff.",
            "Go does not update BKT when grading confidence is below 0.80. Python update_bkt itself always applies the supplied weight; callers were expected to withhold low-confidence evidence.",
            "Go keeps mixed-concept pages when any concept is unmastered, and a forced concept returns to the route. Python build_learning_path selects slides from probabilities only.",
        ],
        "bkt": bkt_cases,
        "guess": guesses,
        "classify": classes,
        "learning_path": path,
        "grading": grades,
    }


def export_agent() -> None:
    import storage

    database = OUT / "agent.db"
    storage.DB_PATH = database
    storage.init_db()
    now = 1_700_000_000.0
    with storage._get_conn() as connection:
        connection.execute(
            """INSERT INTO sessions(id,user_id,user_input,language,final_output,created_at,updated_at)
               VALUES(?,?,?,?,?,?,?)""",
            ("session-python", "learner-1", "学习梯度下降", "zh", "{}", now, now + 1),
        )
        connection.execute(
            """INSERT INTO conversation_turns(session_id,role,content,node,created_at)
               VALUES(?,?,?,?,?)""",
            ("session-python", "user", "我想理解学习率", "input", now),
        )
        connection.execute(
            """INSERT INTO session_titles(session_id,title,score,reason,selected,order_idx)
               VALUES(?,?,?,?,?,?)""",
            ("session-python", "梯度下降入门", 0.91, "覆盖核心概念", 1, 0),
        )
    checkpoint(database)


def export_course() -> None:
    from course_platform.database import Database
    from course_platform.db_models import (
        Artifact,
        AssessmentItem,
        Attempt,
        Concept,
        ConceptEdge,
        ContentUnit,
        CourseBuild,
        CourseVersion,
        DocumentVersion,
        Enrollment,
        ItemResponse,
        MasteryState,
        Slide,
        SourceCollection,
        SourceDocument,
        Tenant,
        User,
    )

    lesson = "梯度下降通过负梯度更新参数。\n学习率控制步长。\n".encode("utf-8")
    deck = b"legacy-python-pptx"
    sources = OUT / "course_sources"
    artifacts = OUT / "course_artifacts"
    sources.mkdir(parents=True, exist_ok=True)
    artifacts.mkdir(parents=True, exist_ok=True)
    (sources / "lesson.md").write_bytes(lesson)
    (artifacts / "deck.pptx").write_bytes(deck)
    database_path = OUT / "course_platform.db"
    database = Database(f"sqlite:///{database_path.as_posix()}")
    database.initialize()
    now = datetime(2026, 1, 1, tzinfo=timezone.utc)
    with database.session() as session:
        session.add(Tenant(id="tenant-1", name="Local", created_at=now))
        session.flush()
        session.add_all([
            User(id="learner-1", tenant_id="tenant-1", subject="local-learner", display_name="学习者", role="student", created_at=now),
            User(id="learner-2", tenant_id="tenant-1", subject="other", display_name="另一位", role="student", created_at=now),
            SourceCollection(id="library-python", tenant_id="tenant-1", name="Python 讲义", description="由 92465fd 模型生成", language="zh", status="ready", source_priority={}, created_at=now, updated_at=now),
        ])
        session.flush()
        session.add(SourceDocument(id="source-python", tenant_id="tenant-1", collection_id="library-python", title="梯度讲义", license_note="CC-BY-4.0", created_at=now))
        session.flush()
        session.add(DocumentVersion(id="document-python", tenant_id="tenant-1", document_id="source-python", version=1, filename="lesson.md", media_type="text/markdown", content_hash=sha256(lesson), storage_uri="course_sources/lesson.md", status="ready", parse_report={"parser": "python-freeze"}, created_at=now))
        session.flush()
        session.add(ContentUnit(id="unit-python", tenant_id="tenant-1", collection_id="library-python", document_version_id="document-python", order_index=0, unit_type="page", heading="梯度", text="负梯度更新参数", locator={"page": 3}, asset_uri=None, token_count=8, created_at=now))
        session.add_all([
            Concept(id="concept-grad", tenant_id="tenant-1", collection_id="library-python", name="梯度下降", normalized_name="梯度下降", description="沿负梯度更新", evidence_refs=["unit-python"], created_at=now),
            Concept(id="concept-rate", tenant_id="tenant-1", collection_id="library-python", name="学习率", normalized_name="学习率", description="控制步长", evidence_refs=["unit-python"], created_at=now),
        ])
        session.flush()
        session.add(ConceptEdge(id="edge-python", tenant_id="tenant-1", from_concept_id="concept-grad", to_concept_id="concept-rate", relation="prerequisite", confidence=0.8, evidence_refs=["unit-python"]))
        session.add(CourseBuild(id="build-python", tenant_id="tenant-1", requested_by="learner-1", collection_id="library-python", selected_title="梯度下降入门", language="zh", duration_minutes=45, intent={}, status="ready", progress=100, stage="ready", coverage_report={}, created_at=now, updated_at=now))
        session.flush()
        session.add(CourseVersion(id="course-python", tenant_id="tenant-1", collection_id="library-python", build_id="build-python", title="梯度下降入门", language="zh", duration_minutes=45, version=1, corpus_snapshot={}, blueprint={"source": "python-freeze"}, generator_version="v1", status="ready", created_at=now))
        session.flush()
        session.add_all([
            Slide(id="page-keep", tenant_id="tenant-1", course_version_id="course-python", order_index=0, title="学习率", layout="content", elements=["控制步长"], speaker_notes="", concept_ids=["concept-rate"], objective_ids=[], evidence_refs=[]),
            Slide(id="page-skip", tenant_id="tenant-1", course_version_id="course-python", order_index=1, title="梯度", layout="content", elements=["沿负梯度"], speaker_notes="", concept_ids=["concept-grad"], objective_ids=[], evidence_refs=[]),
            Artifact(id="artifact-python", tenant_id="tenant-1", course_version_id="course-python", artifact_type="pptx", storage_uri="course_artifacts/deck.pptx", content_hash=sha256(deck), metadata_json={"source": "python-freeze"}, created_at=now),
            AssessmentItem(id="item-python", tenant_id="tenant-1", course_version_id="course-python", item_type="single_choice", stem="负梯度的作用是什么？", options=["增大损失", "减小损失"], answer={"value": "B"}, rationale="使损失下降", rubric={}, concept_ids=["concept-grad"], objective_ids=[], bloom_level="understand", target_difficulty=0.4, evidence_refs=[], active=True, response_count=1),
        ])
        session.flush()
        session.add_all([
            Enrollment(id="enroll-progress", tenant_id="tenant-1", user_id="learner-1", course_version_id="course-python", status="completed", learning_path={"mode": "partial", "slide_ids": ["page-keep"], "mastered_ratio": 0.5}, started_at=now, completed_at=datetime(2026, 2, 1, tzinfo=timezone.utc)),
            Enrollment(id="enroll-user", tenant_id="tenant-1", user_id="learner-2", course_version_id="course-python", status="diagnostic", learning_path={}, started_at=now, completed_at=None),
        ])
        session.flush()
        session.add(Attempt(id="attempt-python", tenant_id="tenant-1", enrollment_id="enroll-progress", attempt_type="diagnostic", status="completed", item_ids=["item-python"], created_at=now, completed_at=datetime(2026, 2, 1, tzinfo=timezone.utc)))
        session.flush()
        session.add(ItemResponse(id="response-python", tenant_id="tenant-1", attempt_id="attempt-python", item_id="item-python", response={"value": "B"}, score=1.0, correct=True, confidence=1.0, hints_used=0, duration_ms=800, created_at=now))
        session.add_all([
            MasteryState(id="mastery-grad", tenant_id="tenant-1", user_id="learner-1", course_version_id="course-python", concept_id="concept-grad", probability=0.95, evidence_count=2, model_version="bkt-v1", updated_at=now),
            MasteryState(id="mastery-rate", tenant_id="tenant-1", user_id="learner-1", course_version_id="course-python", concept_id="concept-rate", probability=0.40, evidence_count=1, model_version="bkt-v1", updated_at=now),
        ])
    database.dispose()
    checkpoint(database_path)


def sha256(body: bytes) -> str:
    return hashlib.sha256(body).hexdigest()


def checkpoint(path: Path) -> None:
    import sqlite3

    connection = sqlite3.connect(path)
    connection.execute("PRAGMA wal_checkpoint(TRUNCATE)")
    connection.close()
    for suffix in ("-wal", "-shm"):
        extra = Path(str(path) + suffix)
        if extra.exists():
            extra.unlink()


if __name__ == "__main__":
    main()
