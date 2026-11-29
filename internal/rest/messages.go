package rest

import (
	"fmt"
	"strings"

	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
)

const remoteKitPath = "/v1/remote/kits/"

// Why: the prompt goes to the user's AI tool, so it must make the tool show the fragments and wait for the user's OK.
const connectionPromptTemplate = `내 AI Kit을 이 AI 도구에 적용해 주십시오.
1. 함께 받은 연결 명령어를 실행해서 AI Kit 구성표(JSON)를 받으십시오. 주소: %s
2. 구성표의 fragments 목록(name, description, mode)을 먼저 사용자에게 보여 주십시오.
3. 사용자가 확인한 뒤에만 적용하십시오. 확인하기 전에는 파일을 만들거나 바꾸지 마십시오.
4. mode가 "%s"인 조각은 이 도구의 기능으로, "%s"인 조각은 규칙 파일의 문장으로 적용하십시오.
5. warnings가 있으면 사용자에게 같이 알려 주십시오.`

func manifestURL(baseURL, kitID string) string {
	return strings.TrimRight(baseURL, "/") + remoteKitPath + kitID
}

// Why: only server-made values (the key, the configured base URL, a UUID) go into the shell command, never user input.
func connectionCommand(accountKey, url string) string {
	return "curl -fsSL -H 'Authorization: Bearer " + accountKey + "' '" + url + "'"
}

func connectionPrompt(url string) string {
	return fmt.Sprintf(connectionPromptTemplate, url, survey.ModeNative, survey.ModeRuleText)
}
