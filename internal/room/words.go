package room

import "strings"

// 256 short words, one per byte. Everybody uses the same list, whatever
// language their nest speaks, so the words can be read aloud and compared.
var list = strings.Fields(`
acid acorn alarm album alien amber angel ankle apple april apron arrow attic bacon badge bagel
baker banana barn basil basket beach beard beaver bell bench berry bishop blanket boat bone book
boot bottle brick bridge broom bubble bucket bugle butter button cabin cable cactus camel candle canoe
carbon carpet carrot castle cello chain cheese cherry chess chimney cigar circus clock cloud clover cobra
coffee comet compass cookie copper coral cotton cousin crab cricket crown cube curtain daisy dancer dentist
desert diamond dice dinner dolphin donkey dragon drum duck eagle echo elbow engine falcon feather fiddle
finger flag flute fork fossil fox frog garden garlic ghost ginger giraffe glove goat gorilla grape
guitar hammer harbor harp hat helmet herring hippo honey hook horse hotel igloo iron island ivory
jacket jaguar jelly jigsaw judge jungle kayak kettle king kitten kiwi ladder lamp lemon leopard library
lizard lobster locket magnet mango maple marble meadow melon mirror mitten monkey moon mosquito muffin mustard
napkin needle ninja noodle nurse oak ocean octopus olive onion opera orange orchid otter owl oyster
paddle panda paper parrot peanut pepper piano pickle pillow pilot pirate planet plum pocket potato puddle
pumpkin puzzle rabbit radio rainbow raven ribbon river robot rocket saddle salmon sandal saturn scarf school
seagull shovel silver skeleton spider spoon squid statue sugar sunday tango teapot temple tiger toaster tomato
tornado tractor trumpet tulip tunnel turtle umbrella uncle unicorn valley vampire velvet violin volcano waffle wagon
anchor candy cloak lantern rooster sausage saxophone
walnut walrus window wizard wolf yacht yogurt zebra zipper
`)

// Words turns a key's fingerprint into six words, 48 bits. Each person has
// their own words from their own key. A false host would have to find another
// key with the same six, and has one evening to do it.
func Words(fp []byte) string {
	if len(fp) < 6 {
		return "?"
	}
	w := make([]string, 6)
	for i := range w {
		w[i] = list[fp[i]]
	}
	return strings.Join(w, " ")
}
