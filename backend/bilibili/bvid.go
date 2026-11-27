package bilibili

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// BV 号与 av 号的换算参数。
//
// BV 号的后 10 位里取了 6 个位置当作 58 进制数，所以换算依赖下面这张字母表的
// 顺序，任何改动都会让结果完全不同。
const (
	bvTable = "fZodR9XQDSUm21yCkr6zBqiveYah8bt4xsWpHnJE7jL5VG3guMTKNPAwcF"
	bvXor   = 177451812
	bvAdd   = 8728348608
)

// bvPositions 是参与编码的 6 个字符在 BV 串里的下标。
var bvPositions = []int{11, 10, 3, 8, 4, 6}

var (
	// 这里用 ID 后缀避免和 ID() 里已有的正则重名
	bvIDPattern = regexp.MustCompile(`^BV1[0-9A-Za-z]{9}$`)
	avIDPattern = regexp.MustCompile(`^[aA][vV](\d+)$`)
)

// BvToAv 把 BV 号换算成 av 号。
func BvToAv(bv string) (int64, error) {
	bv = strings.TrimSpace(bv)
	if !bvIDPattern.MatchString(bv) {
		return 0, errors.New("BV 号格式不正确")
	}

	var result int64
	power := int64(1)
	for _, position := range bvPositions {
		index := strings.IndexByte(bvTable, bv[position])
		if index < 0 {
			return 0, errors.New("BV 号里含有非法字符")
		}
		result += int64(index) * power
		power *= 58
	}
	return (result - bvAdd) ^ bvXor, nil
}

// AvToBv 把 av 号换算成 BV 号。
func AvToBv(av int64) (string, error) {
	if av <= 0 {
		return "", errors.New("av 号必须是正整数")
	}

	value := (av ^ bvXor) + bvAdd
	bv := []byte("BV1  4 1 7  ")
	power := int64(1)
	for _, position := range bvPositions {
		bv[position] = bvTable[value/power%58]
		power *= 58
	}
	return string(bv), nil
}

// ConvertID 识别输入是 BV 号还是 av 号，换算成另一种；也可以直接传视频链接。
func ConvertID(input string) (string, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", errors.New("请输入 BV 号或 av 号")
	}

	// 不是裸号就当成链接解析一次
	if !bvIDPattern.MatchString(input) && !avIDPattern.MatchString(input) {
		bvid, aid := ID(input)
		switch {
		case bvid != "":
			input = bvid
		case aid != 0:
			input = "av" + strconv.FormatInt(aid, 10)
		}
	}

	if match := avIDPattern.FindStringSubmatch(input); len(match) > 1 {
		av, err := strconv.ParseInt(match[1], 10, 64)
		if err != nil || av <= 0 {
			return "", errors.New("av 号格式不正确")
		}
		return AvToBv(av)
	}

	if bvIDPattern.MatchString(input) {
		av, err := BvToAv(input)
		if err != nil {
			return "", err
		}
		return "av" + strconv.FormatInt(av, 10), nil
	}

	return "", errors.New("无法识别，请输入 BV 号、av 号或视频链接")
}
