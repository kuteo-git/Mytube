"""Tests for the weekly report on clips: what it proposes, and when it does not."""
import importlib.util
import os
import random
import re
import subprocess
import sys
from datetime import datetime

_path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "clips-report.py")
_spec = importlib.util.spec_from_file_location("clips_report", _path)
report = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(report)


def views(n, skip, days_ago=1, region="vn", genre="music", **said):
    said = {"followed": False, "outside": False, "most_viewed": False, **said}
    return [report.View(region, genre, 1 if i < n * skip else 12, 0, days_ago, **said) for i in range(n)]


def profile(views, name="a", lean=None, ticked=(), ready=()):
    return report.Profile(name, lean or {}, list(ticked), set(ready), views)


def said(*profiles, trial=None):
    return report.report(profiles, trial, datetime(2027, 1, 3))


def test_what_is_skipped_far_more_is_proposed_with_its_numbers():
    text = said(profile(views(60, .7, genre="cars") + views(200, .2)))
    assert "1. a: bỏ tick hoặc bớt thể loại Xe. Lướt qua 70% của 60 clip, phần so sánh là 20% của 200." in text
    assert "2." not in text


def test_too_few_clips_say_nothing():
    assert "chưa có gì để đề xuất" in said(profile(views(29, 1, region="kr") + views(200, .1)))


def test_no_views_and_no_profiles_propose_nothing():
    for text in (said(), said(profile([])), said(profile([], ticked=["music"]))):
        assert text.endswith("Tuần này chưa có gì để đề xuất.")


def test_a_week_worse_than_the_last():
    assert "tuần này lướt qua nhiều hơn tuần trước" in said(profile(views(150, .5) + views(150, .2, days_ago=9)))


def test_a_genre_ticked_with_nothing_left_to_see():
    text = said(profile(views(5, 0), ticked=["cars", "music"], ready=["music"]))
    assert "tìm thêm nguồn clip Xe" in text and "clip Nhạc" not in text


def test_how_clips_are_chosen_is_left_until_the_trial_is_over():
    text = said(profile(views(80, .8, outside=True) + views(200, .2)), trial=87)
    line = next(line for line in text.splitlines() if "ngoài thể loại" in line)
    assert line.endswith("Để sau khi thử xong hai cách chọn.")
    assert "87 trên 1100 lượt xem" in text


def test_even_weeks_seldom_bring_a_proposal():
    rng = random.Random(1)
    wrong = 0
    for _ in range(200):
        week = [report.View(rng.choice("vn us kr jp".split()), rng.choice("music cars tech news food".split()),
                            1 if rng.random() < .25 else 12, 0, rng.choice([1, 9]), rng.random() < .1, rng.random() < .2,
                            rng.random() < .2) for _ in range(800)]
        wrong += bool(report.proposals([profile(week)]))
    assert wrong <= 10, wrong


def test_the_most_viewed_are_not_blamed_for_their_country():
    week = views(100, .5, region="kr", most_viewed=True) + views(100, .5, region="kr") + \
        views(20, .2, region="us", most_viewed=True) + views(300, .2, region="us")
    text = said(profile(week))
    assert "bớt clip Hàn Quốc" in text and "nhiều view nhất" not in text
    assert "nhiều view nhất của Mỹ" in said(profile(views(60, .6, region="us", most_viewed=True) + views(200, .2, region="us")))


def test_every_genre_and_region_of_the_service_has_a_name():
    domain = os.path.join(os.path.dirname(_path), "..", "services", "clips", "internal", "domain")

    def keys(file, kind):
        with open(os.path.join(domain, file), encoding="utf-8") as source:
            return set(re.findall(rf'\b{kind}\s*=\s*"(\w+)"', source.read()))

    assert keys("genre.go", "Genre") == set(report.GENRES)
    assert keys("clip.go", "Region") == set(report.REGIONS)


def test_a_loop_is_no_skip():
    assert not report.skipped(report.View("vn", "music", 2, 1, 1, False, False, False))


def test_the_exact_test_is_exact():
    # The lady tasting tea: all four right, one way in seventy.
    assert abs(report.chance_of_more(views(4, 1), views(4, 0)) - 1 / 70) < 1e-12


def test_a_database_away_is_said_so():
    done = subprocess.run([sys.executable, _path], capture_output=True, text=True,
                          env={**os.environ, "CLIPS_DATABASE_URL": "postgres://nobody@localhost:1/none"})
    assert done.returncode == 1 and done.stdout == "Không đọc được số liệu TikTok tuần này.\n"
