//go:build unit || integration

package service

import "encoding/json"

var qualityTestSheets = [][]byte{[]byte("overview"), []byte("body"), []byte("wheels"), []byte("pedals"), []byte("chain")}

var qualitySampleGrade = qualityGradeFixture([]int{13, 14, 13, 16, 9, 8, 8, 4})

func qualityGradeFixture(parts []int) string {
	return qualityChainFixture(parts, "connected", "connected", "connected", "connected")
}

func qualityChainFixture(parts []int, states ...string) string {
	findings := []string{
		"嘴与头部相连，眼睛略有偏移", "轮轴稳定，车链略简略", "重心略向前倾", "第4帧脚与踏板有间隙",
		"前后轮均有旋转，后轮略慢", "腿部有轻微跳动", "车身轮廓有重影", "收尾衔接生硬",
	}
	var checks []QualityCheck
	for i, name := range qualityCheckNames {
		checks = append(checks, QualityCheck{Name: name, Max: qualityCheckMaxima[i], Score: parts[i], Frames: []int{1, 4}, Finding: findings[i]})
	}
	notes := map[string]string{
		"connected": "牙盘到后轴有两条平行的传动线",
		"missing":   "牙盘和后轴之间只有车架，未画链条",
		"broken":    "链条在后轮前中断",
		"unclear":   "腿部遮挡后齿轮",
	}
	for i, state := range states {
		checks[1].Chain = append(checks[1].Chain, QualityFrameObservation{Frame: qualityChainFrames[i], State: state, Finding: notes[state]})
	}
	for _, n := range []int{3, 9, 15} {
		checks[6].Road = append(checks[6].Road, QualityFrameObservation{Frame: n, State: "centered", Finding: "车轮落在两侧路沿之间的中部"})
	}
	raw, err := json.Marshal(QualityResult{Parts: parts, Checks: checks, Reason: "姿势自然", Evidence: "第 1–4 帧双脚交替"})
	if err != nil {
		panic(err)
	}
	return string(raw)
}
