package seeder

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var SearchEngines = []string{
	"http://juhanurmihxlp77nkq76byazcldy2hlmovfu2epvl5ankdibsot4csyd.onion/search/?q={query}",                      // Ahmia
	"http://3bbad7fauom4d6sgppalyqddsqbf5u5p56b5k5uk2zxsy3d6ey2jobad.onion/search?q={query}",                       // OnionLand
	"http://iy3544gmoeclh5de6gez2256v6pjh4omhpqdh2wpeeppjtvqmjhkfwad.onion/torgle/?query={query}",                  // Torgle
	"http://amnesia7u5odx5xbwtpnqk3edybgud5bmiagu75bnqx2crntw5kry7ad.onion/search?query={query}",                   // Amnesia
	"http://kaizerwfvp5gxu6cppibp7jhcqptavq3iqef66wbxenh6a2fklibdvid.onion/search?q={query}",                       // Kaizer
	"http://anima4ffe27xmakwnseih3ic2y7y3l6e7fucwk4oerdn4odf7k74tbid.onion/search?q={query}",                       // Anima
	"http://tornadoxn3viscgz647shlysdy7ea5zqzwda7hierekeuokh5eh5b3qd.onion/search?q={query}",                       // Tornado
	"http://tornetupfu7gcgidt33ftnungxzyfq2pygui5qdoyss34xbgx2qruzid.onion/search?q={query}",                       // TorNet
	"http://torlbmqwtudkorme6prgfpmsnile7ug2zm4u3ejpcncxuhpu4k2j4kyd.onion/index.php?a=search&q={query}",           // Torland
	"http://findtorroveq5wdnipkaojfpqulxnkhblymc7aramjzajcvpptd4rjqd.onion/search?q={query}",                       // Find Tor
	"http://2fd6cemt4gmccflhm6imvdfvli3nf7zn6rfrwpsy7uhxrgbypvwf5fad.onion/search?query={query}",                   // Excavator
	"http://oniwayzz74cv2puhsgx4dpjwieww4wdphsydqvf5q7eyz4myjvyw26ad.onion/search.php?s={query}",                   // Onionway
	"http://tor66sewebgixwhcqfnp5inzp5x5uohhdy3kvtnyfxc2e5mxiuh34iid.onion/search?q={query}",                       // Tor66
	"http://3fzh7yuupdfyjhwt3ugzqqof6ulbcl27ecev33knxe3u7goi3vfn2qqd.onion/oss/index.php?search={query}",           // OSS
	"http://torgolnpeouim56dykfob6jh5r2ps2j73enc42s2um4ufob3ny4fcdyd.onion/?q={query}",                             // Torgol
	"http://searchgf7gdtauh7bhnbyed4ivxqmuoat3nm6zfrg3ymkq6mtnpye3ad.onion/search?q={query}",                       // The Deep Searches
	"http://haystak5njsmn2hqkewecpaxetahtwhsbsa64jom2k22z5afxhnpxfid.onion/?q={query}",                             // Haystak
	"http://torchdeedp3i2jigzjdmfpn5ttjhthh5wbmda2rr3jvqjg5p77c54dqd.onion/search.php?query={query}&action=search", // Torch
}

type Searcher struct {
	client *http.Client
}

func NewSearcher(client *http.Client) *Searcher {
	return &Searcher{client: client}
}

// URLCallback is called for each unique URL found during search
type URLCallback func(url string)

// Search performs a search across all engines for a given keyword
// Calls the callback function immediately for each unique URL found
func (s *Searcher) Search(keyword string, callback URLCallback) {
	foundURLs := make(map[string]bool)
	onionRegex := regexp.MustCompile(`https?://[a-z2-7]{56}\.onion`)

	for _, engine := range SearchEngines {
		// Replace {query} with URL-encoded keyword
		targetURL := strings.Replace(engine, "{query}", url.QueryEscape(keyword), -1)

		log.Printf("Searching: %s", targetURL)

		req, err := http.NewRequest("GET", targetURL, nil)
		if err != nil {
			log.Printf("Failed to create request for %s: %v", targetURL, err)
			continue
		}

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		req = req.WithContext(ctx)

		resp, err := s.client.Do(req)
		if err != nil {
			log.Printf("Failed to fetch %s: %v", targetURL, err)
			cancel()
			continue
		}

		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		cancel()

		if err != nil {
			log.Printf("Failed to read body from %s: %v", targetURL, err)
			continue
		}

		matches := onionRegex.FindAllString(string(body), -1)
		count := 0
		for _, match := range matches {
			if !foundURLs[match] {
				foundURLs[match] = true
				count++
				// Call callback immediately for each new URL
				if callback != nil {
					callback(match)
				}
			}
		}
		log.Printf("Found %d unique links on %s", count, targetURL)
	}
}
