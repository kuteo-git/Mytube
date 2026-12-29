package domain

import (
	"regexp"
	"slices"
	"strings"
)

// What says a clip is for children or school pupils: their games, cartoons and
// toys, their exams, and the year of birth a teenager signs a clip with.
var (
	childish = regexp.MustCompile(`^(` + strings.Join([]string{
		`roblox.*|.*roblox|robux|bloxfruits?|minecraft.*|playtogether.*|growagarden|toca(boca|life).*|gacha(life|club).*`,
		`(stealab)?brainrot.*|skibidi.*|stickman.*|animationmemes?|slime.*|squishy.*|labubu|toys?|dochoi.*`,
		`cartoonnetwork|adventuretime|regularshow|nickelodeon|spongebob.*|pixar.*|disney(junior|channel)|peppapig|cocomelon|babyshark|pawpatrol|doraemon|doremon`,
		`kids|forkids|kidsoftiktok|thieunhi|키즈|キッズ`,
		`hocsinh.*|hoctro|tuoihoctro|thcs|thpt.*|onthi.*|thivao.*|hoctoan|toanhoc|lop([1-9]|1[0-2])|studytok|(high|middle)school.*|backtoschool`,
		`2k(8|9|1\d)|0[5-9]|1[0-5]|고등학생|중학생|초등학생|여고생|jk|高校生|中学生|小学生|女子高生|男子高校生`,
	}, "|") + `)$`)
	pupils = regexp.MustCompile(`(?i)\b2k(8|9|1\d)\b|học sinh lớp|ôn thi|thiếu nhi`)
	// Whose clips do not always say it.
	childrensChannels = []string{"cartoonnetwork", "pixar"}
)

// ForChildren is whether a clip says it is made for the young. Many that are
// say nothing, and are left to a dislike.
func (c Clip) ForChildren() bool {
	if slices.Contains(childrensChannels, c.Handle) || pupils.MatchString(c.Caption) {
		return true
	}
	return slices.ContainsFunc(hashtag.FindAllStringSubmatch(strings.ToLower(c.Caption), -1), func(tag []string) bool {
		return childish.MatchString(tag[1])
	})
}
