// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package lexical

import "strings"

// The stopword lists, already folded (lower case, no diacritics). Changing either is a new Version.
const stopwordsPT = `a ao aos aquela aquelas aquele aqueles aquilo as ate com como da das de dela dele deles depois do dos e ela elas ele eles em entre era essa essas esse esses esta estao estas este estes foi ha isso isto ja la lhe mais mas me mesmo meu minha muito na nao nas nem no nos num numa o onde os ou para pela pelas pelo pelos por porque pra qual quais quando que quem sao se sem ser seu sua so sob sobre tambem te tem um uma umas uns voce`

const stopwordsEN = `a about an and are as at be been but by can could did do does for from had has have he her here him his how i if in into is it its my no not of on or our she so than that the their them then there these they this those to was we were what when where which who why will with without would you your`

// stopwords holds both lists.
var stopwords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(stopwordsPT + " " + stopwordsEN) {
		m[w] = true
	}
	return m
}()
