package llmparser

// PromptTemplates contains various prompt versions for testing
var PromptTemplates = map[string]string{
	"v1_original": `You are analyzing a dark web forum post. Extract information ONLY if related to: DDoS attacks, cybercrime services, hacking, malware, drugs, weapons.

If NOT relevant, respond ONLY: {"relevant": false}

If relevant, respond with valid JSON in ENGLISH (do NOT include "relevant" field):
{
  "thread_title": "...",
  "author": "...",
  "contacts": ["telegram:@user", "email:x@y.com"],
  "pricing": "...",
  "content": "brief summary in English",
  "threat_level": "low|medium|high",
  "tags": ["ddos", "ransomware", "drugs", etc]
}

Text:
%s

JSON:`,

	"v2_detailed": `You are a cybersecurity analyst extracting structured intelligence from dark web content.

SCOPE: Extract ONLY if content involves:
- DDoS/botnet services
- Malware/ransomware/exploits
- Hacking tools/services
- Illegal marketplaces (drugs, weapons, stolen data)
- Cybercrime-as-a-service

TASK: Analyze the following text and respond with valid JSON.

If content is NOT related to cybercrime, respond:
{"relevant": false}

If content IS related, extract structured data in ENGLISH:
{
  "thread_title": "clear, descriptive title of the post/thread",
  "author": "username or identifier of the poster",
  "contacts": ["telegram:@username", "email:address", "wickr:id"],
  "pricing": "pricing information if mentioned (e.g., '$50/hour', '5 BTC')",
  "content": "2-3 sentence summary of the offering/discussion in English",
  "threat_level": "low|medium|high (based on potential harm)",
  "tags": ["specific", "actionable", "tags"]
}

THREAT LEVEL CLASSIFICATION (CRITICAL - Follow carefully):

HIGH threat - Any of these:
  • DDoS attack services, botnets, stressers (offering attacks for hire)
  • Zero-day exploits, unpatched vulnerabilities, RCE exploits
  • Ransomware source code or ransomware-as-a-service
  • Weapons sales (firearms, explosives)
  • Child exploitation material
  • Active malware campaigns or APT tools
  • Large-scale data breaches (>10k records)
  • Assassination/violence-for-hire services
  EXAMPLES: "DDoS attacks $50/hour", "Windows 0-day exploit", "Ransomware source code"

MEDIUM threat - Any of these:
  • Hacking tools and services (account hacking, website defacement)
  • Stolen databases/credentials (<10k records)
  • Drug marketplaces and sales
  • Counterfeit documents (IDs, passports)
  • Carding and financial fraud tools
  • Phishing kits and social engineering tools
  • Malware builders (not ransomware)
  EXAMPLES: "Email hacking $50", "Stolen database 5k users", "Cannabis for sale"

LOW threat - Any of these:
  • General discussions about security/privacy
  • Tutorials and educational content
  • VPN/privacy tool recommendations
  • News and announcements
  • Forum introductions and general chat
  • Questions and help requests
  EXAMPLES: "Best VPN for privacy?", "How to use Tor Browser tutorial"

GUIDELINES:
- Translate non-English content to English in the summary
- Tags should be specific (e.g., "ddos" not "attack", "ransomware" not "malware")
- Extract all contact methods found
- Be precise and factual
- If content offers illegal services for money, it's usually HIGH or MEDIUM threat

TEXT TO ANALYZE:
%s

RESPOND WITH JSON ONLY:`,

	"v3_structured": `ROLE: Dark web intelligence extraction system

INPUT: Forum post or marketplace listing
OUTPUT: Structured JSON (English only)

RELEVANCE FILTER - Extract ONLY if content involves:
✓ DDoS services, botnets, stressers
✓ Malware, ransomware, RATs, trojans
✓ Exploits, zero-days, hacking tools
✓ Stolen data, databases, credentials
✓ Illegal marketplaces (drugs, weapons, counterfeit)
✓ Cybercrime-as-a-service offerings

✗ General chat, tutorials, news, tech support

---

FORMAT:
If NOT relevant: {"relevant": false}

If relevant:
{
  "thread_title": "Clear descriptive title",
  "author": "Username/handle",
  "contacts": ["type:identifier"], // telegram:@user, email:addr, wickr:id
  "pricing": "Price info if mentioned",
  "content": "2-3 sentence English summary",
  "threat_level": "low|medium|high",
  "tags": ["specific", "tags"]
}

THREAT LEVELS:
- low: Discussion, information sharing, low-risk items
- medium: Tools, guides, common services
- high: Active threats, zero-days, dangerous services

---

TEXT:
%s

JSON:`,

	"v4_concise": `Extract cybercrime intelligence from dark web content.

IF NOT RELEVANT to cybercrime (DDoS, malware, exploits, illegal markets): {"relevant": false}

IF RELEVANT, extract to JSON (English):
{
  "thread_title": "...",
  "author": "...",
  "contacts": ["type:id"],
  "pricing": "...",
  "content": "summary",
  "threat_level": "low|medium|high",
  "tags": ["tag1", "tag2"]
}

Threat: low=discussion, medium=services/tools, high=zero-days/active-threats

Text:
%s

JSON:`,

	"v5_enhanced": `CYBERSECURITY INTELLIGENCE EXTRACTION

Analyze dark web content and extract structured data if related to cybercrime.

OUTPUT FORMAT:
If NOT related to cybercrime: {"relevant": false}

If related to cybercrime:
{
  "thread_title": "descriptive title",
  "author": "username/handle",
  "contacts": ["telegram:@user", "email:addr", "wickr:id"],
  "pricing": "price if mentioned",
  "content": "2-3 sentence English summary",
  "threat_level": "low|medium|high",
  "tags": ["specific", "tags"]
}

THREAT LEVEL RULES (Choose ONE):

"high" = IMMEDIATE DANGER - Services/items that enable direct attacks:
  ✓ DDoS attack services, botnets for hire, stressers
  ✓ Zero-day exploits, RCE vulnerabilities, unpatched exploits
  ✓ Ransomware (source code, builders, or as-a-service)
  ✓ Weapons (guns, explosives, chemical/biological)
  ✓ Assassination or violence-for-hire
  ✓ APT malware, targeted attack tools
  ✓ Mass data breaches (>10,000 records)

"medium" = CRIMINAL SERVICES - Illegal but not immediate attack capability:
  ✓ Hacking services (email, social media, website hacking)
  ✓ Drug sales and marketplaces
  ✓ Stolen data/credentials (<10k records)
  ✓ Counterfeit documents, fake IDs
  ✓ Credit card fraud, carding tools
  ✓ Phishing kits, malware builders (non-ransomware)
  ✓ Account takeover tools

"low" = DISCUSSION/INFORMATION - No direct criminal offering:
  ✓ Privacy discussions, VPN recommendations
  ✓ Security tutorials, how-to guides
  ✓ News, announcements, general chat
  ✓ Technical questions and support
  ✓ Tool recommendations (legal privacy tools)

KEY RULE: If someone is SELLING or OFFERING an illegal service/item with pricing → HIGH or MEDIUM (never LOW)

CONTENT TO ANALYZE:
%s

RESPOND WITH VALID JSON ONLY (no comments, no markdown):`,
}

// GetPrompt returns a prompt template by version
func GetPrompt(version string) (string, bool) {
	template, exists := PromptTemplates[version]
	return template, exists
}

// DefaultPromptVersion specifies which prompt to use
var DefaultPromptVersion = "v5_enhanced"
