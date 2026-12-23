// wordFilter.go 实现基于字典树（Trie）的敏感词过滤：
// 启动时把词库文件逐行读入并构建字典树，之后中间件调用 FindWords/FindWordsNoUserId 检查文本中是否包含敏感词。
package util

import (
	"bufio"
	"demotest/common/config"
	"os"
	"strings"
	"time"
	"unicode"

	"go.uber.org/zap"
)

// TrieNode 表示字典树的节点。
type TrieNode struct {
	children map[rune]*TrieNode
	isEnd    bool // 为 true 表示从根到该节点拼出的字符串是一个完整敏感词
}

// WordsTrie 表示敏感词字典树（只有根节点）。
type WordsTrie struct {
	root *TrieNode
}

// SearchResult 表示匹配结果。
type SearchResult struct {
	UserID      int64
	CurrentTime time.Time
	Text        string
	Words       []string // 命中的敏感词列表
}

// normalizeLetters 只保留字母（中文、英文等 unicode 字母）并统一转小写。
// 插入敏感词和匹配文本都使用这套规则，保证两边清洗方式一致（标点、空格、数字、emoji 等全部忽略）。
func normalizeLetters(text string) []rune {
	result := make([]rune, 0, len(text))
	for _, r := range text {
		if unicode.IsLetter(r) {
			result = append(result, unicode.ToLower(r))
		}
	}
	return result
}

// NewTrieNode 创建一个字典树节点。
func NewTrieNode() *TrieNode {
	return &TrieNode{
		children: make(map[rune]*TrieNode),
		isEnd:    false,
	}
}

// WorldFilter 全局敏感词字典树，由 InitWordFilter() 初始化，供中间件使用。
var WorldFilter *WordsTrie

// NewWordsTrieFromFile 从文件中加载敏感词并创建字典树（只插入敏感词原文，不再插入拼音，避免误伤正常英文/用户名）。
func NewWordsTrieFromFile(filePath string) (*WordsTrie, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	trie := &WordsTrie{root: NewTrieNode()}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		word := strings.TrimSpace(scanner.Text())
		if word == "" {
			continue
		}
		trie.insertWord(strings.ToLower(word))
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}

	return trie, nil
}

// insertWord 向字典树中插入一个词语（只保留字母并转小写）。
func (trie *WordsTrie) insertWord(word string) {
	chars := normalizeLetters(word)
	if len(chars) == 0 {
		return
	}
	node := trie.root
	for _, char := range chars {
		if _, ok := node.children[char]; !ok {
			node.children[char] = NewTrieNode()
		}
		node = node.children[char]
	}
	node.isEnd = true
}

// findAll 返回文本中包含的所有敏感词（忽略大小写、去重）。
// 对每个起始位置都从根走一遍字典树，避免错过重叠的敏感词（如 "ab"+"bc" 在 "abc" 中都能命中）。
func (trie *WordsTrie) findAll(text string) []string {
	if trie == nil || trie.root == nil {
		return nil
	}
	runeText := normalizeLetters(text)
	if len(runeText) == 0 {
		return nil
	}
	var words []string
	seen := make(map[string]struct{})
	for i := 0; i < len(runeText); i++ {
		node := trie.root
		for j := i; j < len(runeText); j++ {
			child, ok := node.children[runeText[j]]
			if !ok {
				break
			}
			node = child
			if node.isEnd {
				word := string(runeText[i : j+1])
				if _, exists := seen[word]; !exists {
					seen[word] = struct{}{}
					words = append(words, word)
				}
			}
		}
	}
	return words
}

// FindWords 返回文本中包含的敏感词列表（忽略大小写），并记录 UserID。
func (trie *WordsTrie) FindWords(text string, userID int64) SearchResult {
	return SearchResult{
		UserID:      userID,
		CurrentTime: time.Now(),
		Text:        text,
		Words:       trie.findAll(text),
	}
}

// FindWordsNoUserId 返回文本中包含的敏感词列表（忽略大小写）。
func (trie *WordsTrie) FindWordsNoUserId(text string) SearchResult {
	return SearchResult{
		CurrentTime: time.Now(),
		Text:        text,
		Words:       trie.findAll(text),
	}
}

// InitWordFilter 初始化全局敏感词过滤器：读取词库文件并构建字典树；失败时返回 error 由启动入口决定是否退出。
func InitWordFilter() error {
	trie, err := NewWordsTrieFromFile(config.WordFilterFilePath)
	if err != nil {
		zap.S().Errorw("无法加载敏感词文件", "path", config.WordFilterFilePath, "err", err)
		return err
	}
	WorldFilter = trie
	zap.S().Infof("敏感词过滤器初始化成功")
	return nil
}
