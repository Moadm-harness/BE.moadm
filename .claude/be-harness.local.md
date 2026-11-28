---
preset: go
language: ko
codexMode: none
# codexModels:                                              # 기본(미변경)이면 이 주석 2줄 그대로, 변경했으면 실제 codexModels 블록으로 교체
#   review: { provider: zai, model: glm-5.3, effort: high }

buildCommand: "go build ./..."
testCommand:  "go test ./..."
lintCommand:  "golangci-lint run"
typeCheckCommand: ""
makeTestCommand: ""

runServerCommand: "go run ./cmd/server"
serverUrl: "http://localhost:8080"
e2eEnabled: true
apiDocsPath: ""
frontendRepo: "Moadm-harness/FE.moadm"

sourceDirs: ["cmd", "internal"]
testDirs:   ["cmd", "internal"]

mainBranch: dev
featureBranchPrefix: feat/
hotfixBranchPrefix:  fix/

commitPrefixes: [Add, Fix, Del, Refactor, Doc, Test, Chore, WIP]
commitCoAuthor: ""

projectConventions: []
---

# Project Notes

(프로젝트별 메모는 아래에 자유롭게 작성)
