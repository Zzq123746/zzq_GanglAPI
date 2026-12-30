//go:build unit || integration

package service

import "encoding/json"

var qualityTestSheets = [][]byte{[]byte("overview"), []byte("body"), []byte("wheels"), []byte("pedals")}

var qualitySampleGrade = qualityGradeFixture([]int{13, 14, 13, 16, 9, 8, 8, 4})

func qualityGradeFixture(parts []int) string {
	findings := []string{
		"嘴与头部相连，眼睛略有偏移", "轮轴稳定，车链略简略", "重心略向前倾", "第4帧脚与踏板有间隙",
		"前后轮均有旋转，后轮略慢", "腿部有轻微跳动", "车身轮廓有重影", "收尾衔接生硬",
	}
	var checks []QualityCheck
	for i, name := range qualityCheckNames {
		checks = append(checks, QualityCheck{Name: name, Max: qualityCheckMaxima[i], Score: parts[i], Frames: []int{1, 4}, Finding: findings[i]})
	}
	raw, err := json.Marshal(QualityResult{Parts: parts, Checks: checks, Reason: "姿势自然", Evidence: "第 1–4 帧双脚交替"})
	if err != nil {
		panic(err)
	}
	return string(raw)
}
