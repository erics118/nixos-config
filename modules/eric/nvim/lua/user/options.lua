vim.g.mapleader = " "

-- filetypes where per-window ui (dropbar, indent guides, relative numbers) stays off
vim.g.ignored_ui_filetypes = {
    "",
    "alpha",
    "fugitive",
    "help",
    "NeogitCommitView",
    "NeogitConsole",
    "NeogitStatus",
    "NvimTree",
    "TelescopePrompt",
    "trouble",
}

-- nvim-tree replaces netrw
vim.g.loaded_netrw = 1
vim.g.loaded_netrwPlugin = 1

vim.g.yaml_recommended_style = 0

local o = vim.o

o.exrc = true

-- enable mouse support
o.mouse = "a"

-- show line numbers
o.number = true
o.relativenumber = true

-- scroll offsets
o.scrolloff = 3
o.sidescrolloff = 10

-- one global statusline
o.laststatus = 3

-- the default with '1000 in place of '100: v:oldfiles is shared across folders
-- and the dashboard keeps only the current folder's files
-- rfugitive: keeps fugitive's git-revision buffers out of v:oldfiles
o.shada = "!,'1000,<50,s10,h,r/tmp/,r/private/,rfugitive:"

-- the statusline shows the mode, so the cmdline doesn't repeat -- INSERT --
o.showmode = false

-- the cmdline takes no row until it is in use
o.cmdheight = 0

-- always show tab line (bufferline)
o.showtabline = 2

-- completion height
o.pumheight = 15

-- idle delay for CursorHold and swap writes
o.updatetime = 250

-- wait for the next key of a mapping, like the : after q
o.timeoutlen = 300

-- the cmdline types like insert mode, so it gets the same bar cursor
o.guicursor = "n-v-sm:block,i-c-ci-ve:ver25,r-cr-o:hor20,t:block-blinkon500-blinkoff500-TermCursor"

-- default border for floating windows (hover, signature help, etc.)
o.winborder = "rounded"

-- split directions
o.splitbelow = true
o.splitright = true
o.wrap = false
o.ignorecase = true
o.smartcase = true

-- tab settings
o.shiftwidth = 4
o.tabstop = 4
o.softtabstop = 4
o.expandtab = true

-- always show 1 column of sign column (gitsigns, etc.)
o.signcolumn = "yes:1"

-- true colors
o.termguicolors = true

-- hide the ~ on lines past the end of the buffer
o.fillchars = "eob: "

-- undo history persists across restarts, in stdpath("state")/undo
o.undofile = true

-- :q with unsaved changes asks to save instead of failing
o.confirm = true

-- visual block can extend past the end of short lines
o.virtualedit = "block"

-- :s previews every matching line in a split, including off-screen ones
o.inccommand = "split"

-- folding via treesitter. files open fully unfolded, use zc/zo/za to manage
o.foldmethod = "expr"
o.foldexpr = "v:lua.vim.treesitter.foldexpr()"
o.foldenable = true
o.foldlevel = 99
o.foldlevelstart = 99

-- filetypes Neovim doesn't detect on its own or detects as something else, like .tex, which it would often call plaintex
-- hujson gets jsonc so jsonls, prettier, and colorizer apply
vim.filetype.add({
    extension = {
        hujson = "jsonc",
        mdx = "markdown",
        mxx = "cpp",
        tex = "tex",
    },
    pattern = {
        [".*/%.ssh/config%.local"] = "sshconfig",
    },
})

-- only override clipboard provider over SSH; locally use pbcopy/pbpaste (or xclip)
if vim.env.SSH_TTY ~= nil then
    local function paste()
        return { vim.fn.split(vim.fn.getreg('"'), "\n"), vim.fn.getregtype('"') }
    end
    vim.g.clipboard = {
        name = "OSC 52",
        copy = {
            ["+"] = require("vim.ui.clipboard.osc52").copy("+"),
            ["*"] = require("vim.ui.clipboard.osc52").copy("*"),
        },
        paste = { ["+"] = paste, ["*"] = paste },
    }
end
