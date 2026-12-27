# How to use OpsTrellis

This guide shows each new feature step by step. The names in **bold** are the words you see on the screen.

| I want to… | Open | Who can do it |
| --- | --- | --- |
| [Find weaknesses in my app](#1-check-my-app) | Security → **Check my app** | Everyone who sees the project |
| [Pay less for the cloud](#2-cut-my-cloud-cost) | Cost → **Cut my cloud cost** | People with cost access |
| [Know why a build failed](#3-builds) | Releases → **Builds** | Everyone with releases access |
| [Know if a release is safe](#3-builds) | Releases → **Builds** | Everyone with releases access |
| [Find out why something broke](#4-why-did-it-break) | An incident → **Why did it break?** | Everyone who sees the incident |
| [Do the same good steps each time](#5-workflows) | **Workflows** | Managers set up and approve |
| [Run a runbook with a team](#6-run-a-runbook-step-by-step) | **Workflows** | Everyone with operations access asks, a manager approves |
| [See who owns what](#7-service-map) | Services → **Service map** | Everyone who sees the project |
| [See my numbers for the week](#8-team-overview) | Overview → **Team overview** | Everyone |
| [Decide what the AI may do](#9-ai-settings) | Settings and access → **Assistant** | Managers |
| [Close the access of somebody who leaves](#10-when-somebody-leaves) | Settings and access → the person | Administrators |
| [See what is not connected](#11-connections) | Settings and access → **Integration health** | Managers |

Four rules hold everywhere:

- The AI only advises. A person approves, releases, merges and changes things.
- What is not known is shown as **Unknown**. It is never shown as zero.
- You see only the projects that you may see.
- Every important action is kept in the activity record. That record can only grow.

The older parts of the product (requests, changes, on-call, maintenance, IAM) are in [FLOWS.md](./FLOWS.md) and [FEATURES.md](./FEATURES.md).

## Before you start: set up the server once

The owner of the server does this. The product works without these values, but the parts in the last column stay off. The full list is in [CONFIGURATION.md](./CONFIGURATION.md).

| Setting | What to put in | Without it |
| --- | --- | --- |
| `SECRET_MASTER_KEY` | A random text of at least 32 characters, for example from `openssl rand -base64 48`. Keep a copy in a safe place. | Nobody can save a key for API checks |
| `COPILOT_API_KEY` | The key of your AI model | Fixed rules still answer. There are no AI texts |
| `GITHUB_APP_ID`, `GITHUB_APP_SLUG`, `GITHUB_APP_PRIVATE_KEY`, `GITHUB_APP_CLIENT_ID`, `GITHUB_APP_CLIENT_SECRET` | The values of your own GitHub App | Repositories are read with the shared server access, and there are no pull request comments |
| `NEXT_PUBLIC_API_URL`, `DEVOPS_FRONTEND_URL` | The public addresses of the API and the portal | Jira and links in messages can't bring people back |
| `LINEAR_API_KEY`, `LINEAR_TEAM_ID` | A Linear key and the id of the team that gets the tickets. A Jira space of the project comes first | Workflows make tickets only in Jira |
| `RESTART_KEY_…` | A key of a cluster that may only restart workloads. You choose the end of the name, such as `RESTART_KEY_TEST` | Nobody can restart a workload |
| `LOG_KEY_…` | A read-only key of your log tool, such as `LOG_KEY_SHOP` | Incidents show no log lines |
| `CHECK_BROWSER_PATH` | The place of Chromium on the server. Its image must be built with `WITH_BROWSER=true` | Pages are tested without a real browser |
| `SMTP_HOST` and the other `SMTP_` values | Your mail server | Messages stay in the app |

**Make the GitHub App.** On GitHub, open **Settings → Developer settings → GitHub Apps → New GitHub App**.

1. Set **Setup URL** to `https://<your portal>/security/connect-github`, and turn on the option to ask people for OAuth sign-in during installation.
2. Set the callback address to the same page.
3. Give these repository permissions: **Contents** read, **Pull requests** write, **Commit statuses** write, **Actions** read (write, if managers may run failed builds again), **Checks** read, **Metadata** read.
4. Choose the event **Pull request**. Use the webhook address `https://<your API>/api/webhooks/github` and the same secret as `GITHUB_WEBHOOK_SECRET`.
5. Create a private key and put the values in the server settings.

**Give people access.** A person needs two kinds of team, set in the Admin portal: a DevOps team opens the pages, and a portal team with access to the project opens its records. Without the second one, the pages are empty. An administrator sees all projects on the new pages, but only the cloud accounts of their own teams.

**Change a project.** Open **Projects** and click a project. A side panel shows the owner team, who can use it, who approves, and its services. Press **Edit** to change the name, description, status, owner team, services, team access or approval rules, then **Save**.

**Add or remove a service.** In **Edit**, look under **Services this project can use**. Tick a service to add it, untick it to remove it, then **Save**. A cloud is added with its first service and removed with its last one. To change the environments or the code, or to delete the project, choose **open the full form**.

## 1. Check my app

Checks a web address, a repository or an API for known weaknesses. A first check only reads, and takes about five minutes.

### Start a check

1. Open **Security → Check my app** and press **Start a check**.
2. Choose what to check:
   - **Web address** reads up to 50 public pages and their scripts, like a visitor.
   - **Code** reads one repository: code, saved keys, setup files and packages. Nothing from the repository is run.
   - **API** compares your API file with what the API really answers. Add the API file first, see below.
3. Choose the project. Enter the address, or choose the repository.
4. Tick **I own this or may check it** and press **Start the check**.

You can leave the page. The check goes on. Press **Stop** at any time, and it stops within ten seconds.

### Read the result

1. **Your apps** has one card for each app, the one that needs help most first. Press a card to see only that app. A site and a repository are one app when both have the same service in **Places and settings**.
2. Choose what to see:
   - **Fix now**: critical and high problems, the most urgent on top.
   - **Fix later**: medium and low problems, and problems without a rating.
   - **Incidents**: problems that already have an open incident.
   - **Closed**: fixed, accepted for now, or not a real problem.
3. One row is one thing to do. If one update solves 20 weaknesses, you see one row. Press **Show all** to see each of them.
4. A problem is a weakness, not always an incident. **Should be an incident** means it is critical, proven, and used in real attacks or open to the internet. A package that is only used to develop or build the app never gets this mark. Press **Open an incident**. The form is filled in, and the incident then shows on the problem.
5. Open a problem. You see what is wrong, the **Proof**, **What could happen** and **How to fix it**.
6. Press **Explain with AI** for an easier text and a suggested code change. Test the change before you use it.
7. Set an **Owner** and a date in **Fix before**, or link a change, ticket or Jira.
8. After the fix, press **Check again**. The problem closes only when the check no longer finds it.

The version in **How to fix it** is the first safe one in the version line you use, so you don't have to jump to a new main version.

**Command** on the problem page updates one package of npm or Go. Run it on a new branch and run your tests.

**Possible attack routes** shows problems of one app that are worse together: a door to the internet, a problem behind it, and a saved key. A route comes from fixed rules. It is possible, not proven. Fixing one step breaks it.

**Package problems** close by themselves when a scan reads the same file and sees that the package was updated or removed. The history of the problem says which version it was and is now. They stay open when the file could not be read in full, or when the public list of weaknesses did not answer.

If you can't fix it now, open **Accept it for now** and give a reason and a date. It comes back after that date.

**What was checked** lists both what was looked at and what was not. An empty result does not prove that the app is safe.

### Repeat it, or share it

- On a finished check, use **Repeat this check** to run it every day, week or month.
- On a problem in your code, press **Draft a test with AI**. Read the test before you run it. It must fail now and pass after the fix. A manager must first allow lines of code in the AI settings.
- Press **Download the report** for a file that you can give to a manager, customer or auditor.

### Check each pull request

1. Open **Check my app → Places and settings** and press **Connect GitHub**.
2. Choose the repositories on GitHub. You come back to OpsTrellis.
3. For each repository, choose **Do not check**, **Check and comment**, or **Check, comment, and mark serious problems as failed**.

One comment lists only the problems that the pull request adds. More pushes update the same comment.

### Turn a suggested fix into a pull request

OpsTrellis can open a draft pull request for three kinds of fixes: an npm package, a Kubernetes crash and a Terraform difference. It is off until a manager turns it on.

1. On GitHub, allow the app to write **Contents** and **Pull requests**.
2. Open **Check my app → Places and settings**. Under **Pull requests from suggestions**, tick the repository.
3. On the problem, crash or difference, press **Show the change**. You see the exact lines.
4. Press **Open the pull request**. A person reviews and merges it on GitHub.

OpsTrellis never merges, never writes to the main branch, and never touches build files. If the file changed since you looked, you see the new lines first. When a file is a template, or a value is set by a variable, nothing is changed and the page says why. In a public repository the pull request does not say the reason, only the link to the page.

An npm package is updated only when the new version needs the same other packages as the old one. Otherwise run npm yourself.

### Test the running site

Active tests send requests to the site, so they need proof that it is yours.

1. In **Places and settings**, open the site.
2. Under **Is this site yours?** choose one way: put a file on the site, add a DNS record, or put a file in its repository.
3. Press **I did this, look now**. The proof lasts 90 days.
4. Under **Limits**, set the speed, the allowed hours and the paths that must never be called.

When the owner added a browser to the server, the test also opens the pages in it. It finds text that runs as a script and keys that a page keeps in the browser. It never opens another address, and it sends nothing that changes data.

For production, press **Ask for approval** and give a reason. Two other managers must approve it, and the approval ends after seven days.

### Check an API

1. Open the site in **Places and settings** and go to **API file**.
2. Add your OpenAPI 3 or Swagger 2 file as JSON, and enter the **Address of the API**.
3. To find out if one person can read the data of another, save two test sign-ins under **Saved keys**. Use test accounts only. A saved key is never shown again.
4. Choose them as **Test sign-in 1** and **Test sign-in 2**, and add a sample record of the first one.
5. Press **Save the API file**, and start a check of kind **API**.

### Use the results of another tool

Send a SARIF file from Semgrep, Gitleaks, Trivy or a similar tool to `POST /api/devops/security/inventories?repository_id=<number>`. The number of a repository is in the address of its page. The problems join the same list.

## 2. Cut my cloud cost

Reads your cloud account and its bill, finds savings, and proves them on the next bills. OpsTrellis can't change anything in the account.

| Cloud | Resources | Bill | Savings |
| --- | --- | --- | --- |
| AWS | Yes | Yes | Yes |
| Azure | Yes | Yes | Not yet |
| Google Cloud | Yes | Not yet | Not yet |

### Connect an AWS account

1. In AWS, make a role that OpsTrellis may use, with only these permissions:

   ```json
   {
     "Version": "2012-10-17",
     "Statement": [{
       "Effect": "Allow",
       "Action": [
         "ce:GetCostAndUsage",
         "ec2:Describe*",
         "cloudwatch:GetMetricStatistics",
         "rds:DescribeDBInstances",
         "elasticloadbalancing:DescribeLoadBalancers"
       ],
       "Resource": "*"
     }]
   }
   ```

2. In OpsTrellis, open **Cloud → Cloud accounts** and add the account with this role.
3. Open **Cost → Cut my cloud cost** and press **Read the bill now**. It takes a few minutes.

AWS asks 0.01 USD for each page of the bill. That is a few cents a day.

### Connect an Azure or Google Cloud account

The owner of the server puts a key there first. Nobody types a key into OpsTrellis.

1. Make a sign-in that can only read:
   - Azure: an app registration with the roles **Reader** and **Cost Management Reader** on the subscription.
   - Google Cloud: a service account with the role **Cloud Asset Viewer** on the project, and the Cloud Asset API turned on.
2. Save its key as a setting of the server, for example `AZURE_READ_KEY` or `GOOGLE_READ_KEY`:
   - Azure: `{"tenant_id":"…","client_id":"…","client_secret":"…"}`
   - Google Cloud: the JSON key file of the service account.
   - For savings, Google Cloud also needs the role **Compute Viewer**, and the Compute Engine API turned on.
   - For the bill of Google Cloud, turn on **Cloud Billing export to BigQuery** (standard usage cost). Give the service account **BigQuery Data Viewer** on that data set and **BigQuery Job User** on its project. Then add one line to the key: `"billing_table":"project.dataset.gcp_billing_export_v1_…"`. Google may ask money for each read. One read never covers more than 20 GB.
3. Add the account under **Cloud → Cloud accounts**. Choose **Server secret reference** and enter the name of the setting, not the key.
4. Open **Cost → Cut my cloud cost** and press **Read the bill now**.

For Azure and Google Cloud, the savings are disks and addresses that nothing uses, and Azure servers that are off but still paid for. Their amount is **Unknown**, because the bill does not show a price for one resource.

### Make a saving

1. Open a saving in the list. You see why it was found, how it was counted, what to do and how to go back.
2. Press **Ask for approval**. Another person presses **Approve**.
3. Make the change yourself. The page shows the commands or code. Then press **I made the change**.
4. OpsTrellis looks at the bill after seven full days. The saving becomes **Proven on the bill** or **Not seen on the bill**.

If something goes wrong, follow **How to go back** and press **I took the change back**. If you don't want a saving, open **We don't want this saving** and say why.

### Ask about the bill

Type a question in **Ask about your bill**, such as "Why did the bill go up this week?" The answer uses only numbers from your bill.

Under **Accounts** you can turn on **Read every day** and **Weekly message to managers**.

## 3. Builds

Reads GitHub Actions and GitLab pipelines. It never merges anything. For GitLab the server needs `GITLAB_TOKEN`.

**See slow and unreliable builds.** Open **Releases → Builds** and choose a **Repository**. **Slow and unreliable builds** compares the usual time now with the time before. A build counts as unreliable when it failed and then passed without a new commit.

**Find out why a build failed.**

1. Under **Failed builds**, press **Why did it fail?**
2. You see the cause, what to do, and the lines of the log.
3. For more help, press **Ask the AI for a fix**. A manager must first allow lines of code for builds in the AI settings.
4. If another try can help, a manager presses **Run the failed jobs again**. A build that also releases will release again, so it is refused while releases are paused.

**Check a release.**

1. Under **Is this release safe?** enter the pull request number and press **Check this release**.
2. You see the risk and each reason: checks, review, size, tests, what it touches, open incidents, and paused releases.
3. **After the release** says what to watch.

The same pull request always gets the same answer, because fixed rules count the risk. This part works for GitHub only.

**Start a build.** Only managers see this.

1. Under **Start a build**, press **Choose a build to start** and choose one. It runs on the main branch.
2. If its name sounds like a release, enter the number of an approved change of the same project.
3. Press **Start on main**. While releases are paused, no build starts.

**Begin with a ready build file.** Open **Build file for a new project** and choose Node.js, Go or Python. Copy the file into your repository. It only runs tests and holds no keys.

## 4. Why did it break?

Open an incident. **Why did it break?** shows at most three things that happened shortly before:

- a change to the same service
- an open incident of a service that this one needs
- a problem at an outside provider
- a Kubernetes failure
- a cloud resource that was removed

Each one has a link to the proof and one check to do. These are possible causes only. To confirm one, use **Recent changes** or the review on the same page. Press **Ask the AI what to check first** for a short text.

For good results, each service needs its owner and **Depends on**. Set them on the page of the service, under **Services → Service inventory**.

**Open the logs of that time** opens your own log tool at the right service and time. A manager sets it once for each project:

1. In your log tool, search for one service and copy the address.
2. On an incident, open **Link the logs** and paste it.
3. Put `{service}`, `{from}` and `{to}` in the place of the service and the two times. If your tool counts in milliseconds, use `{from_ms}` and `{to_ms}`.

OpsTrellis does not read the logs itself.

### Many alerts, one incident

Alerts of the same project and environment that start within 10 minutes join one incident, when they are about the same service or about services that need each other.

- The card **Alerts** on the incident lists all of them in order. **Most likely start** is a guess with its reason, not a proof.
- Press **Move out** when an alert does not belong there. It gets its own incident and never joins again.
- A serious alert of another service still calls its people.
- The incident goes on until every alert has recovered.
- A manager changes the minutes under **When alerts join**. 0 turns it off for the project.

An alert without a service or an environment always gets its own incident.

### Write a runbook from an incident

1. Finish the incident. A manager then sees **Write a runbook from this**.
2. Press **Make a draft**. The steps come from the notes and actions of the incident. Open **Where each step comes from** to see the record behind each one.
3. Change the text, and press **Save the runbook**. If the service already has a runbook, the new steps are added to its end.

Nothing is saved before that. Names, email addresses and passwords are taken out. Without an AI model you get the recorded steps in their order.

### Fix a Kubernetes crash

Open **Kubernetes → Kubernetes failures** and choose one. **What may help** knows four reasons: out of memory, image not found, health check failed, and a missing setting. For anything else it says **Unknown**.

Copy the text, or [open a pull request](#turn-a-suggested-fix-into-a-pull-request). This never changes the cluster. After the merge, the card says whether the same crash came back.

### See the log lines of an incident

An incident and a release show the lines ten minutes before and after, when a log tool is connected. It works with Loki for lines and Tempo for failed requests.

1. An administrator opens an incident of the project and chooses **Connect a log tool**. Enter the address, the search for one service and the name of the server setting with the key. Never enter the key itself.
2. Press **Show the log lines** or **Show failed requests**. Every view is recorded.
3. **Ask the AI what stands out** sends only the cleaned lines to your AI model.

Keys, emails and phone numbers are hidden. Names of people are not recognised. Without an answer from the tool it says **Unknown** with the reason.

### Restart a workload

Restarts are off until an administrator turns them on. Try them on a test cluster first.

1. The owner makes a key in the cluster that may only read and patch deployments in the chosen namespaces, and saves it as a `RESTART_KEY_…` server setting.
2. An administrator opens **Kubernetes → Restarts**, allows the cluster with the name of that setting and a limit for one hour, and presses **Turn restarts on**.
3. Anybody with write access opens a workload, presses **Show what will change**, gives a reason and presses **Ask for approval**.
4. A second person opens **Restarts** and approves or refuses it. Nobody can approve their own request.

The result stays on the page: **Worked**, **Failed** or **Unknown**. A restart has no undo. Any manager can press **Turn all restarts off** at any time.

### Decide about an access request

Open **Cloud → IAM → Approvals** and choose a request. You see the facts, a suggestion with its reasons, and a reply that you can change. Fixed rules make the suggestion. For a high risk or a live environment it always says that a full review is needed.

- **Approve** or **Reject** sends the reply with your decision.
- **Send as a question** asks the person first. They answer under **My requests**.

## 5. Workflows

A workflow waits for an event and then does a few steps. It asks a person first.

### Turn on a ready one

1. Open **Workflows**, then **Ready workflows**, and press **Use this**. There are five: a release fails, a serious weakness is found, spending jumps, Kubernetes reports a failure, a service level goal is at risk.
2. Choose the project. You can limit it to one service or environment.
3. Press **Test on past events**. You see what would have happened. The test does nothing.
4. Set **How it runs** to **On, ask a person first** and press **Save workflow**.

### Approve a run

1. Managers get a message. Open **Workflows → Waits for a person**.
2. Look at each step, its risk and its way back.
3. Press **Approve** or **Refuse**. Nothing runs before that.

The steps run in order and stop at the first one that fails.

| Step | Risk | Way back |
| --- | --- | --- |
| Tell the managers | Low | None, the message is sent |
| Find the runbook | Low | Nothing is changed |
| Write down the way back | Low | Nothing is changed |
| Make a ticket | Medium | A Linear ticket is archived. Close a Jira ticket in Jira |
| Open an incident | Medium | **Take this step back** closes it |
| Pause releases for 4 hours | High | **Take this step back** ends the pause |

### Let it run alone

A workflow may run alone when all its steps have low risk and people approved 20 clean runs. The page shows how many there are. Then press **Change** and choose **On, run alone**. After one failure it asks again. A changed workflow starts counting from zero.

## 6. Run a runbook step by step

1. Write the runbook in **Knowledge → Runbooks**. Put each step on its own line as `1.`, `2.` or `-`.
2. Open **Workflows → Run a runbook step by step**, or press **Run a runbook** on an incident.
3. Choose the runbook and press **Ask for approval**. Another manager approves it.
4. Do each step, write a short note, and press **This step is done**. If it does not work, press **It did not work, stop here**.

OpsTrellis does not run the commands for you. It keeps who did which step and when.

## 7. Service map

Open **Services → Service map** and choose a service. You see its owner, code, last release, open incidents, open problems, cloud resources, what it needs and what uses it.

**Will it survive a failure?** lists known gaps, such as no owner, no runbook, only one server, or a database without backup.

**What the internet can reach** lists servers, databases and load balancers that are open to everyone, with the ports. Another rule in the network may still stop a visitor. This is read for AWS only.

**What fills up** says when a database will be full, if it goes on as before. It needs 14 days of numbers. Until then the answer is **Unknown**.

**Restore tests** shows when each database was last restored as a test. A manager restores a copy, then enters the day, the result and the minutes. OpsTrellis never restores anything itself.

**Resources without a service** lists cloud resources that nobody claimed. A manager chooses the service and presses **Save**. A `service` tag in AWS does the same by itself.

**Compare Terraform with the cloud** finds what somebody changed, made or deleted by hand.

1. Get the state, for example with `terraform show -json > state.json`.
2. Choose the AWS account and the file, and press **Compare**.
3. Each difference says what to do. **Fix it** shows the two ways out:
   - **Keep the version of the cloud** writes the value into the code, as a [pull request](#turn-a-suggested-fix-into-a-pull-request).
   - **Go back to the code** lists the steps and says whether the server restarts. You run Terraform yourself.
   - For a resource that is not in Terraform, you get the text to import it.

Your browser reads the file. Only the name, number, type and size of each resource are sent, and nothing is saved. Servers, disks, databases, load balancers, addresses and NAT gateways are compared.

## 8. Team overview

Open **Overview → Team overview** and choose your role in **Show it for**. **Do this next** has at most three things. The numbers compare this week with the week before.

Every Monday at 07:00 UTC, each manager gets the management numbers as a short message.

### Prepare for an audit

Open **Security → Evidence**. Only a manager who sees every project gets this part.

- **Facts for an audit** counts from the records, for example how many live changes were approved. Each one is **Proof found**, **Gap** or **Unknown**. This is no certificate.
- **Backups are tested** is proof only when every database has a restore test that worked. Write the tests down in the [service map](#7-service-map).
- **Accounts that nobody uses** lists accounts without use for 90 days.
- **Answer a customer questionnaire** drafts an answer for each question. It says "Yes" only when the records prove it. Read each answer before you send it.

## 9. AI settings

Open **Settings and access → Assistant**. Under **Where AI may be used** set for each area:

- **On**: if it is off, the fixed rules still answer
- **May see lines of code**: off until you turn it on
- **Uses a month**: when it is used up, the fixed rules answer

Keys and personal data are taken out before anything is sent. The page shows the uses, and the price if the owner set it.

**Are the suggestions useful?** on the same page counts what people did with them in the last 90 days. Only managers see it.

## 10. When somebody leaves

Open **Settings and access → People**, choose the person and set **Last day**. After that day they can't sign in and their API keys stop. The page says how many open incidents they still own, so you can give those to somebody else first. Leave the date empty while the person stays.

## 11. Connections

Open **Settings and access → Integration health**. **OpsTrellis server** says in plain words which setting is still missing. **Cloud accounts** shows when each account was read.

## A separate test site

Until you have one, every pushed pull request updates your live site. To make a test site:

1. Make a second environment on your host with its own database, Redis, keys and address. This costs money each month.
2. Set `APP_ENV=test`, `TEST_SITE_PASSWORD` (at least 14 characters) and `ALLOW_NONPROD_APP_ENV_WITH_REMOTE_DB=true` there. The last one allows a hosted database outside production. Never set it on the live site.
3. Before its first start, run `backend test-site reset` there. It fills the empty database with sample records and the people `test.manager` and `test.engineer`. Run it again at any time to start fresh.
4. In GitHub, set the variables `RAILWAY_ENVIRONMENT_ID_DEV`, `NEXT_PUBLIC_API_URL_DEV` and `BACKEND_API_URL_DEV` to the test site. Pull requests then update only the test site.

The command refuses every database that it did not fill itself, so it can't empty the live one.

**Try two copies.** Set the number of copies of the API to 2 on the test site. Then run this in `devops-frontend`, with an account of the test site:

```bash
TEST_SITE_API=https://api-staging.example.com TEST_SITE_USER=test.manager TEST_SITE_PASSWORD='…' node scripts/two-copies.mjs
```

It checks that both copies answer, and that signing in and out counts on both. It refuses the live site.

## When something does not work

| You see | Do this |
| --- | --- |
| **The server has no master key yet** | The owner sets `SECRET_MASTER_KEY` and starts the server again |
| **AI is off** or no AI text | Check **Assistant**: is the area on, and are there uses left? Is `COPILOT_API_KEY` set? |
| **The GitHub App may not read builds yet** | Give the app reading rights for **Actions**, **Checks** and **Pull requests**, then accept them on GitHub |
| **The GitHub App may not open pull requests yet** | Allow writing of **Contents** and **Pull requests** in the settings of the app, then accept it on GitHub |
| **Not everything could be read** on an account | Open it. It names the missing AWS permission |
| **Not proven** after the DNS record | Wait some minutes and press **I did this, look now** again |
| A workflow did not start | Is it on, and do the project, service and environment fit? Use **Test on past events** |
| **Someone already decided on this run** | Reload the page. A run can be decided only once |
