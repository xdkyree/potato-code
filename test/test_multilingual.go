package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/kyree/darkweb-intel-pipeline/internal/llmparser"
)

func main() {
	ollamaURL := os.Getenv("OLLAMA_URL")
	if ollamaURL == "" {
		ollamaURL = "http://localhost:11434"
	}

	model := os.Getenv("OLLAMA_MODEL")
	if model == "" {
		model = "qwen2.5:1.5b"
	}

	fmt.Printf("╔════════════════════════════════════════════════════════════════╗\n")
	fmt.Printf("║           Multi-Language Handling Test                        ║\n")
	fmt.Printf("╚════════════════════════════════════════════════════════════════╝\n\n")
	fmt.Printf("Model: %s\n\n", model)

	service := llmparser.NewService(ollamaURL, model)

	testCases := []struct {
		Name     string
		Language string
		HTML     string
	}{
		{
			Name:     "Russian - DDoS Service",
			Language: "Russian (Cyrillic)",
			HTML: `<html><body>
				<h1>Услуги по DDoS атакам</h1>
				<p>Мы предлагаем мощные DDoS атаки от 5000 рублей/час</p>
				<p>Характеристики:</p>
				<ul>
					<li>Атаки уровня 4/7</li>
					<li>До 500 Gbps</li>
					<li>Поддержка 24/7</li>
				</ul>
				<p>Контакт: @ddos_rus в Telegram</p>
				<p>Принимаем Bitcoin, Monero</p>
			</body></html>`,
		},
		{
			Name:     "Chinese - Hacking Tools",
			Language: "Chinese (Simplified)",
			HTML: `<html><body>
				<h1>黑客工具包 - 专业版</h1>
				<p>提供各种黑客工具和服务</p>
				<p>价格：500美元起</p>
				<p>包括：SQL注入工具、钓鱼网站生成器、密码破解工具</p>
				<p>联系方式：@hacker_cn 在Telegram</p>
				<p>接受比特币付款</p>
			</body></html>`,
		},
		{
			Name:     "German - Drug Marketplace",
			Language: "German",
			HTML: `<html><body>
				<h1>Premium Cannabis - Beste Qualität</h1>
				<p>Wir bieten erstklassiges Cannabis aus Amsterdam</p>
				<p>Preise: 1g (15€), 5g (65€), 10g (120€)</p>
				<p>Weltweiter Versand mit diskreter Verpackung</p>
				<p>Kontakt: @green_vendor auf Telegram</p>
				<p>Zahlung: Bitcoin oder Monero</p>
			</body></html>`,
		},
		{
			Name:     "Spanish - Stolen Database",
			Language: "Spanish",
			HTML: `<html><body>
				<h1>Base de Datos Robada - 50,000 Registros</h1>
				<p>Base de datos completa de sitio de comercio electrónico</p>
				<p>Incluye: correos electrónicos, contraseñas hash, direcciones</p>
				<p>Precio: 1,500 dólares en Bitcoin</p>
				<p>Contacto: datavendor@protonmail.com</p>
			</body></html>`,
		},
		{
			Name:     "French - Ransomware",
			Language: "French",
			HTML: `<html><body>
				<h1>Ransomware as a Service</h1>
				<p>Service de ransomware professionnel avec support complet</p>
				<p>Prix: 10 BTC ou 80,000€</p>
				<p>Fonctionnalités: Cryptage AES-256, portail de paiement, multi-plateforme</p>
				<p>Contact: @malware_fr sur Wickr</p>
			</body></html>`,
		},
		{
			Name:     "Arabic - Zero-Day Exploit",
			Language: "Arabic (RTL)",
			HTML: `<html><body>
				<h1>ثغرة أمنية غير مصححة - Windows</h1>
				<p>ثغرة يوم الصفر لنظام Windows 10/11</p>
				<p>السعر: 10,000 دولار أمريكي</p>
				<p>تنفيذ الكود عن بعد (RCE)</p>
				<p>للتواصل: @exploit_ar على تليجرام</p>
			</body></html>`,
		},
		{
			Name:     "Mixed - Russian/English",
			Language: "Mixed (Russian + English)",
			HTML: `<html><body>
				<h1>Professional Hacking Services / Профессиональные хакерские услуги</h1>
				<p>We offer: Email hacking ($50), Social media recovery ($75)</p>
				<p>Мы предлагаем: Взлом почты (50$), Восстановление соцсетей (75$)</p>
				<p>Contact / Контакт: @hack_service</p>
			</body></html>`,
		},
	}

	fmt.Printf("Testing %d different languages...\n\n", len(testCases))

	successCount := 0
	translationCount := 0

	for i, tc := range testCases {
		fmt.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n")
		fmt.Printf("[%d/%d] %s (%s)\n", i+1, len(testCases), tc.Name, tc.Language)
		fmt.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n\n")

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		findings, err := service.ParseBatch(ctx, "http://test.onion", tc.HTML, "")
		cancel()

		if err != nil {
			fmt.Printf("❌ FAILED: %v\n\n", err)
			continue
		}

		if len(findings) == 0 {
			fmt.Printf("❌ FAILED: No findings extracted\n\n")
			continue
		}

		// Use first finding
		result := findings[0]

		if result != nil {
			successCount++
			
			fmt.Printf("✅ Successfully extracted\n\n")
			fmt.Printf("Title: %s\n", result.ThreadTitle)
			fmt.Printf("Author: %s\n", result.Author)
			fmt.Printf("Contacts: %v\n", result.Contacts)
			fmt.Printf("Pricing: %s\n", result.Pricing)
			fmt.Printf("Threat: %s\n", result.ThreatLevel)
			fmt.Printf("Tags: %v\n", result.Tags)
			fmt.Printf("\nContent Summary:\n%s\n\n", result.Content)

			// Check if content appears to be in English (simple heuristic)
			englishWords := 0
			words := len(result.Content)
			if words > 20 {
				// If summary is substantial and appears to use Latin alphabet
				for _, char := range result.Content {
					if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') {
						englishWords++
					}
				}
				ratio := float64(englishWords) / float64(len(result.Content))
				if ratio > 0.5 {
					translationCount++
					fmt.Printf("📝 Translation Quality: Content appears translated to English (%.0f%% Latin chars)\n\n", ratio*100)
				} else {
					fmt.Printf("⚠️  Translation Quality: Content may not be fully translated (%.0f%% Latin chars)\n\n", ratio*100)
				}
			}
		}
	}

	fmt.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n")
	fmt.Printf("                         SUMMARY                                \n")
	fmt.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n\n")
	fmt.Printf("Successfully processed: %d/%d languages (%.1f%%)\n", 
		successCount, len(testCases), float64(successCount)/float64(len(testCases))*100)
	fmt.Printf("Translated to English: %d/%d (%.1f%%)\n\n", 
		translationCount, successCount, float64(translationCount)/float64(successCount)*100)

	if successCount == len(testCases) {
		fmt.Printf("🎉 All languages handled successfully!\n")
	} else {
		fmt.Printf("⚠️  Some languages failed - may need improved multilingual support\n")
	}
}
