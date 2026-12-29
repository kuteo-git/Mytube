"""A week of TikTok clips, and what might be done better: to be read by the
household on a Sunday. It reads the clips database, writes nothing, and only
proposes.

    python3 clips-report.py [--not PROFILE] [--trial PROFILE SINCE]

--trial also counts the views the two ways of reading a taste (domain.Ways)
are to be judged by. The two are never compared here: looked at early, chance
looks like an answer.

A proposal needs MANY clips on both sides and a difference chance would show
in one report of twenty at most, however many questions the report asks.
"""
import argparse
import json
import math
import os
import statistics
import subprocess
import sys
from collections import Counter, namedtuple
from datetime import datetime

DATABASE = os.environ.get("CLIPS_DATABASE_URL", "postgres://clips_svc:clips_dev@localhost:5432/localyoutube")
MANY = 30
CHANCE = 0.05
TRIAL_VIEWS = 1100
SKIPPED_WITHIN = 3

REGIONS = {"vn": "Việt Nam", "us": "Mỹ", "kr": "Hàn Quốc", "jp": "Nhật Bản"}
GENRES = {
    "animation": "Hoạt hình", "entertainment": "Giải trí", "beauty": "Làm đẹp", "games": "Trò chơi", "comedy": "Hài",
    "life": "Đời sống", "drama": "Phim, truyện", "fashion": "Thời trang", "food": "Ăn uống", "sport": "Thể thao",
    "animals": "Thú cưng", "news": "Tin tức", "cars": "Xe", "knowledge": "Kiến thức", "health": "Sức khoẻ",
    "tech": "Công nghệ", "music": "Nhạc", "trending": "Xu hướng",
}

View = namedtuple("View", "region genre watched loops days_ago followed outside most_viewed")
Profile = namedtuple("Profile", "name lean ticked ready views")
# What is said if the first clips are skipped more often than the second.
Question = namedtuple("Question", "proposal first second held")

SQL = """
WITH most AS (SELECT region, percentile_disc(0.9) WITHIN GROUP (ORDER BY plays) AS plays FROM clips GROUP BY region)
SELECT json_build_object(
  'name', t.user_id, 'lean', t.lean, 'ticked', t.genres,
  'ready', (SELECT coalesce(json_agg(DISTINCT c.genre), '[]') FROM clips c WHERE c.ready_at IS NOT NULL AND c.region = ANY (t.regions)
            AND NOT EXISTS (SELECT FROM views v WHERE v.user_id = t.user_id AND v.clip_id = c.id)),
  'views', (SELECT coalesce(json_agg(json_build_array(c.region, c.genre, v.watched_s, v.loops,
              extract(epoch FROM now() - v.first_at) / 86400,
              EXISTS (SELECT FROM follows f WHERE f.user_id = t.user_id AND f.handle = c.handle),
              cardinality(t.genres) > 0 AND NOT c.genre = ANY (t.genres), c.plays >= most.plays)), '[]')
            FROM views v JOIN clips c ON c.id = v.clip_id JOIN most USING (region)
            WHERE v.user_id = t.user_id AND v.first_at > now() - interval '14 days'))
FROM tastes t ORDER BY t.user_id"""


def query(sql):
    done = subprocess.run(
        ["psql", DATABASE, "-XAtc", sql], check=True, capture_output=True, text=True, timeout=60,
        env={**os.environ, "PGOPTIONS": "-c search_path=clips -c default_transaction_read_only=on"})
    return done.stdout.splitlines()


def profile_of(row):
    row = json.loads(row)
    return Profile(row["name"], row["lean"] or {}, row["ticked"], set(row["ready"]), [View(*v) for v in row["views"]])


def skipped(view):
    return view.watched < SKIPPED_WITHIN and view.loops == 0


def chance_of_more(first, second):
    """How often chance alone has the first skipped this much more than the
    second (Fisher's exact test, one side)."""
    a, n = sum(map(skipped, first)), len(first)
    k, total = a + sum(map(skipped, second)), n + len(second)

    def choose(n, k):
        return math.lgamma(n + 1) - math.lgamma(k + 1) - math.lgamma(n - k + 1)

    return sum(math.exp(choose(k, x) + choose(total - k, n - x) - choose(total, n))
               for x in range(max(a, n - total + k), min(n, k) + 1))


def split(views, by):
    return [v for v in views if by(v)], [v for v in views if not by(v)]


def questions(profile):
    week, before = split(profile.views, lambda v: v.days_ago < 7)
    for region in sorted({v.region for v in week}):
        yield Question(f"bỏ tick hoặc bớt clip {REGIONS[region]}", *split(week, lambda v: v.region == region), held=False)
    for genre in sorted({v.genre for v in week}):
        yield Question(f"bỏ tick hoặc bớt thể loại {GENRES[genre]}", *split(week, lambda v: v.genre == genre), held=False)
    yield Question("tìm xem vì sao tuần này lướt qua nhiều hơn tuần trước", week, before, held=False)
    yield Question("cho kênh đang theo dõi ra thưa hơn", *split(week, lambda v: v.followed), held=True)
    yield Question("bớt clip ngoài thể loại đã chọn", *split(week, lambda v: v.outside), held=True)
    # Within one region: the regions liked least show the most of these.
    for region in sorted({v.region for v in week}):
        yield Question(f"bớt dùng clip nhiều view nhất của {REGIONS[region]}",
                       *split([v for v in week if v.region == region], lambda v: v.most_viewed), held=True)


def percent(views):
    return f"{100 * sum(map(skipped, views)) / len(views):.0f}%"


def proposals(profiles):
    asked = [(p, q) for p in profiles for q in questions(p) if min(len(q.first), len(q.second)) >= MANY]
    out = []
    for p, q in asked:
        if chance_of_more(q.first, q.second) * len(asked) < CHANCE:
            out.append(f"{p.name}: {q.proposal}. Lướt qua {percent(q.first)} của {len(q.first)} clip, phần so sánh là "
                       f"{percent(q.second)} của {len(q.second)}." + (" Để sau khi thử xong hai cách chọn." if q.held else ""))
    for p in profiles:
        for genre in p.ticked:
            if genre not in p.ready and any(v.days_ago < 7 for v in p.views):
                out.append(f"{p.name}: tìm thêm nguồn clip {GENRES[genre]}. Đã tick mà không còn clip nào chờ xem.")
    return out


def shares(counts, names):
    total = sum(counts.values())
    return ", ".join(f"{names[k]} {100 * n / total:.0f}%" for k, n in Counter(counts).most_common(5))


def summary(profile):
    week = [v for v in profile.views if v.days_ago < 7]
    if not week:
        return []
    lines = [f"{profile.name}: {len(week)} clip, {sum(v.watched for v in week) / 60:.0f} phút",
             f"  Một nửa số clip được xem quá {statistics.median(v.watched for v in week):.0f} giây, lướt qua {percent(week)}",
             "  Nước: " + shares(Counter(v.region for v in week), REGIONS),
             "  Thể loại: " + shares(Counter(v.genre for v in week), GENRES)]
    for key, names, label in (("regions", REGIONS, "nước"), ("genres", GENRES, "thể loại")):
        if profile.lean.get(key):
            lines.append(f"  YouTube, {label}: " + shares(profile.lean[key], names))
    return lines


def report(profiles, trial, today):
    lines = [f"TikTok trên Mytube, 7 ngày tới {today:%d/%m}", ""]
    for p in profiles:
        if said := summary(p):
            lines += said + [""]
    if trial is not None:
        lines += [f"Thử hai cách chọn: {min(trial, TRIAL_VIEWS)} trên {TRIAL_VIEWS} lượt xem.", ""]
    if said := proposals(profiles):
        lines += ["Đề xuất, chờ duyệt:"] + [f"{i}. {p}" for i, p in enumerate(said, 1)]
    else:
        lines.append("Tuần này chưa có gì để đề xuất.")
    return "\n".join(lines)


def main():
    args = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    args.add_argument("--not", dest="without", action="append", default=[], metavar="PROFILE")
    args.add_argument("--trial", nargs=2, metavar=("PROFILE", "SINCE"))
    args = args.parse_args()
    try:
        profiles = [p for p in map(profile_of, query(SQL)) if p.name not in args.without]
        trial = None
        if args.trial:
            user, since = args.trial[0].replace("'", "''"), datetime.fromisoformat(args.trial[1]).isoformat()
            trial = int(query(f"SELECT count(*) FROM views WHERE odds_feeling IS NOT NULL AND user_id = '{user}' AND first_at >= '{since}'")[0])
    except (subprocess.SubprocessError, OSError, ValueError) as failure:
        print("Không đọc được số liệu TikTok tuần này.")
        print(getattr(failure, "stderr", None) or failure, file=sys.stderr)
        return 1
    print(report(profiles, trial, datetime.now()))
    return 0


if __name__ == "__main__":
    sys.exit(main())
